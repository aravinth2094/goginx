.SILENT: vet test build

GOTEST=go test
GORELEASERCMD=goreleaser
FLAGS=--snapshot --clean

all: vet test build
vet:
	go vet ./...
test:
	${GOTEST} ./... -timeout 30s -v -cover
build:
	${GORELEASERCMD} ${FLAGS}