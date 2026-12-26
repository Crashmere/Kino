GO ?= go
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
DEPLOY := bash $(HOME)/agent-config/skills/server-operations/scripts/deploy.sh

.PHONY: web build linux test deploy rollback portal nginx

web:
	npm --prefix web run build

build: web
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/kino ./cmd/kino

linux: web
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/kino-linux-amd64 ./cmd/kino

test:
	$(GO) test ./...

deploy:
	$(DEPLOY) deploy

rollback:
	$(DEPLOY) rollback

portal:
	$(DEPLOY) portal

nginx:
	$(DEPLOY) nginx
