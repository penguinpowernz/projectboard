build:
	CGO_ENABLED=1 go build .

install: build
	cp projectboard ~/bin

deb: build
	install -m755 projectboard dpkg/usr/bin/projectboard
	IAN_DIR=dpkg ian add -u
	IAN_DIR=dpkg ian pkg 
