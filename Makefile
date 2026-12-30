.PHONY: run test test-js build fmt-check vet check

run:
	go run ./cmd/kiritori

test:
	go test ./...

# Node の標準テストだけを使う（パッケージは入れない）
test-js:
	node --test web/range.test.js

build:
	go build -o bin/kiritori ./cmd/kiritori

fmt-check:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...

check: fmt-check vet test test-js
