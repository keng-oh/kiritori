.PHONY: run test js test-js build fmt-check vet check

# npm ci が書くファイルを目印にして、依存が変わったときだけ入れ直す
node_modules/.package-lock.json: package-lock.json
	npm ci --ignore-scripts

# ブラウザ側の JS を web/static/dist/ に作る。Go の実行ファイルに埋め込むので、先に行う
js: node_modules/.package-lock.json
	npm run build

run: js
	go run ./cmd/kiritori

test:
	go test ./...

test-js: node_modules/.package-lock.json
	npm run check
	npm test

build: js
	go build -o bin/kiritori ./cmd/kiritori

fmt-check:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...

check: fmt-check vet js test test-js
