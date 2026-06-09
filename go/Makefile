.PHONY: fmt test race vet build check
fmt:
	gofmt -w $$(find . -name '*.go' -type f)
test:
	go test ./...
race:
	go test -race ./...
vet:
	go vet ./...
build:
	mkdir -p /tmp/symphony-go-build
	go build -o /tmp/symphony-go-build/symphony ./cmd/symphony
check: fmt test race vet build
