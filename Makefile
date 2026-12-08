.PHONY: all build build-api build-web run dev-api dev-web test clean

GO ?= go

all: build-web build-api

build-api:
	mkdir -p bin
	$(GO) build -o bin/jumai ./cmd/jumai

build-web:
	cd web && npm install && npm run build

build: all

run: build-api
	./bin/jumai

dev-api:
	$(GO) run ./cmd/jumai -addr :8080

dev-web:
	cd web && npm install && npm run dev

test:
	$(GO) test -v ./...

clean:
	rm -rf bin web/dist
