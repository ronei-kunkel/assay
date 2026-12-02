.PHONY: build test vet fmt gate check clean

build:
	go build -o bin/assay ./cmd/assay

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

gate: build
	./bin/assay contract validate --all --strict

check: vet test gate

clean:
	rm -rf bin
