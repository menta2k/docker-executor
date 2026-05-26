BINARY := docker-executor
PKG := ./cmd/docker-executor

.PHONY: build test cover vet lint run image clean tidy

build:
	go build -trimpath -o bin/$(BINARY) $(PKG)

test:
	go test -race ./...

cover:
	go test -race -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

vet:
	go vet ./...

tidy:
	go mod tidy

run: build
	./bin/$(BINARY) --api-key=$(API_KEY)

image:
	docker build -t $(BINARY):latest .

clean:
	rm -rf bin coverage.out
