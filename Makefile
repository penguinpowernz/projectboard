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
apk:
	mkdir -p dist
	cd phoneapp && ANDROID_NDK_HOME=/usr/lib/android-sdk/ndk/26.2.11394342 fyne package -os android -release
	mv phoneapp/Projectboard.apk dist/

# Desktop preview of the phone UI in a phone-shaped window.
runapk:
	cd phoneapp && CGO_ENABLED=1 go run .
