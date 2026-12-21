COMMIT := $(shell git describe --always --dirty --abbrev=12 2>/dev/null || echo unknown)

build:
	CGO_ENABLED=1 go build -ldflags "-X main.buildCommit=$(COMMIT)" .

install: build
	cp projectboard ~/bin

deb: build
	install -m755 projectboard dpkg/usr/bin/projectboard
	IAN_DIR=dpkg ian add -u
	IAN_DIR=dpkg ian pkg 

# Phone app. Needs ANDROID_NDK_HOME and the fyne CLI matching fyne v2.8:
#   go install fyne.io/tools/cmd/fyne@latest
phone-apk:
	cd phoneapp && fyne package -os android -release

# Desktop preview of the phone UI in a phone-shaped window.
phone-run:
	cd phoneapp && go run -tags mobile .
