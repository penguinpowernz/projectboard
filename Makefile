COMMIT := $(shell git describe --always --dirty --abbrev=12 2>/dev/null || echo unknown)

build:
	CGO_ENABLED=1 go build -ldflags "-X main.buildCommit=$(COMMIT)" .

install: build
	cp projectboard ~/bin

deb: build
	install -m755 projectboard dpkg/usr/bin/projectboard
	IAN_DIR=dpkg ian add -u
	IAN_DIR=dpkg ian pkg 
