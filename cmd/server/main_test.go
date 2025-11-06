package main

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mongodb"
)

func TestMain_InvalidConfig(t *testing.T) {
	if os.Getenv("BE_CRASH_TEST") == "1" {
		os.Unsetenv("MONGO_URI")
		os.Unsetenv("MONGO_DB")
		main()
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=TestMain_InvalidConfig")
	cmd.Env = append(os.Environ(), "BE_CRASH_TEST=1")
	err := cmd.Run()

	exitError, ok := err.(*exec.ExitError)
	require.True(t, ok)
	require.False(t, exitError.Success())
}

func TestMain_GracefulShutdown(t *testing.T) {
	if os.Getenv("SKIP_INTEGRATION") != "" {
		t.Skip("Skipping integration test")
	}

	if os.Getenv("BE_GRACEFUL_TEST") == "1" {
		mongoURI := os.Getenv("TEST_MONGO_URI")
		if mongoURI == "" {
			t.Fatal("TEST_MONGO_URI not set")
		}

		os.Setenv("MONGO_URI", mongoURI)
		os.Setenv("MONGO_DB", "test_graceful")
		os.Setenv("PORT", "18080")

		go main()

		time.Sleep(2 * time.Second)

		syscall.Kill(syscall.Getpid(), syscall.SIGTERM)

		time.Sleep(2 * time.Second)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	mongoContainer, err := mongodb.RunContainer(ctx,
		testcontainers.WithImage("mongo:7"),
	)
	require.NoError(t, err)
	defer func() {
		if err := mongoContainer.Terminate(ctx); err != nil {
			t.Logf("failed to terminate container: %s", err)
		}
	}()

	mongoURI, err := mongoContainer.ConnectionString(ctx)
	require.NoError(t, err)

	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=TestMain_GracefulShutdown")
	cmd.Env = append(os.Environ(),
		"BE_GRACEFUL_TEST=1",
		"TEST_MONGO_URI="+mongoURI,
	)

	err = cmd.Start()
	require.NoError(t, err)

	time.Sleep(5 * time.Second)

	err = cmd.Process.Signal(syscall.SIGTERM)
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	select {
	case err := <-done:
		if err != nil {
			if exitError, ok := err.(*exec.ExitError); ok {
				t.Logf("Process exited with code: %d", exitError.ExitCode())
			} else {
				require.NoError(t, err)
			}
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Process did not exit gracefully")
	}
}