.SILENT: test build

GOTEST=go test
GORELEASERCMD=goreleaser
FLAGS=--snapshot --clean

all: test build
test:
	${GOTEST} ./... -timeout 30s -v -cover
build:
	${GORELEASERCMD} ${FLAGS}