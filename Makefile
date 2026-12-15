# SPDX-License-Identifier: MIT

.PHONY: fmt fmt-check vet test build pre-push

fmt:
	gofmt -w .

fmt-check:
	@out="$$(gofmt -l .)"; \
	if [ -n "$$out" ]; then \
		echo "Unformatted Go files:"; \
		echo "$$out"; \
		exit 1; \
	fi

vet:
	go vet ./...

test:
	go test -race -count=1 ./...

build:
	go build ./...

pre-push: fmt-check vet test build
