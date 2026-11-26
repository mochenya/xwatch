.PHONY: fmt fmt-check vet test test-live build check clean

BIN := bin/xwatch

fmt:
	gofmt -w .

fmt-check:
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "以下文件未格式化，请运行 make fmt:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

vet:
	go vet ./...

test:
	go test -race ./...

test-live:
	go test -tags=live -v ./internal/provider/fxembed/...

build:
	go build -o $(BIN) ./cmd/xwatch

check: fmt-check vet test build

clean:
	rm -rf bin
