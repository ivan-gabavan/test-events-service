.PHONY: generate build docker test test-unit test-integration test-race test-coverage test-bench

generate:
	go generate ./api

build: generate
	go build -o bin/server ./cmd/server

docker:
	docker build -t events-service:latest .

test:
	go test ./... -v

test-unit:
	go test ./internal/worker/... ./internal/service/... ./internal/http/... -v -short

test-integration:
	go test ./internal/repository/... ./internal/service/service_test.go -v

test-race:
	go test ./... -race -timeout 10m

test-coverage:
	go test ./... -coverprofile=coverage.out -covermode=atomic
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report generated: coverage.html"
	@go tool cover -func=coverage.out | grep total | awk '{print "Total coverage: " $$3}'

test-bench:
	go test ./... -bench=. -benchmem -run=^$$

clean:
	rm -rf bin/ coverage.out coverage.html

run-local:
	docker-compose up -d

stop-local:
	docker-compose down

