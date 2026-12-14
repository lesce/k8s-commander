BINARY  := bin/k8s-commander
MOCK    := bin/mock-kubectl

.PHONY: all build mock test lint fmt vet clean run

all: build

build:
	go build -o $(BINARY) .

mock: build
	go build -o $(MOCK) ./cmd/mock-kubectl
	@echo "run: K8S_COMMANDER_KUBECTL=\"$(MOCK)\" ./$(BINARY)"

run: build
	./$(BINARY)

test:
	go test ./...

fmt:
	gofmt -w .

vet:
	go vet ./...

lint: fmt vet
	@echo "lint ok"

clean:
	rm -rf bin
