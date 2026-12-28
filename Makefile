.PHONY: all build test fmt vet tidy clean check

# The repository holds two Go modules: the main one, which depends on
# nothing in its family, and plugin, the engine plugin protocol, which
# carries gRPC and plugin-registry so a consumer of the main module never
# pulls them. Every target runs in each.
MODULES := . plugin

all: build

build:
	@for m in $(MODULES); do (cd $$m && go build ./...) || exit 1; done

test:
	@for m in $(MODULES); do (cd $$m && go test -race ./...) || exit 1; done

fmt:
	go tool gofumpt -w . 2>/dev/null || gofmt -w .

vet:
	@for m in $(MODULES); do (cd $$m && go vet ./...) || exit 1; done

tidy:
	@for m in $(MODULES); do (cd $$m && go mod tidy) || exit 1; done

clean:
	go clean -testcache

check: vet test
