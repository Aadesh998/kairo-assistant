BIN := kairo
PREFIX := $(HOME)/.local/bin
MODELS := $(HOME)/.kairo/models
PIPER_VOICE := https://huggingface.co/rhasspy/piper-voices/resolve/main/en/en_US/lessac/medium/en_US-lessac-medium.onnx
VERSION := $(shell sed -n "s/^version: \([0-9.]*\).*/\1/p" app/pubspec.yaml)

build:
	go build -o $(BIN) .

install: build
	mkdir -p $(PREFIX)
	cp $(BIN) $(PREFIX)/$(BIN).new
	mv -f $(PREFIX)/$(BIN).new $(PREFIX)/$(BIN)

run: build
	./$(BIN) start

vet:
	go vet ./...

models:
	mkdir -p $(MODELS)
	curl -L -o $(MODELS)/ggml-base.en.bin https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base.en.bin
	curl -L -o $(MODELS)/en_US-lessac-medium.onnx $(PIPER_VOICE)
	curl -L -o $(MODELS)/en_US-lessac-medium.onnx.json $(PIPER_VOICE).json

hotkey:
	sudo install -Dm644 scripts/keyd-kairo.conf /etc/keyd/kairo.conf
	sudo systemctl enable keyd
	sudo systemctl restart keyd

clean:
	rm -f $(BIN)

# Flutter needs ninja; the Android SDK's copy works when the system has none.
FLUTTER := PATH="$$PATH:$(lastword $(wildcard $(HOME)/Android/Sdk/cmake/*/bin))" flutter
APP := $(HOME)/.local/share/kairo-app

desktop-build:
	cd app && $(FLUTTER) build linux --release

desktop: desktop-build
	mkdir -p $(APP) $(HOME)/.local/share/applications
	cp -r app/build/linux/x64/release/bundle/. $(APP)/
	sed 's|@APP@|$(APP)|g' scripts/kairo-app.desktop > $(HOME)/.local/share/applications/dev.kairo.kairo_app.desktop

apk:
	cd app && $(FLUTTER) build apk --release --target-platform android-arm64
	@echo "Install on your phone: app/build/app/outputs/flutter-apk/app-release.apk"

# Both downloads for a GitHub release, in dist/.
release: desktop-build apk
	rm -rf dist && mkdir -p dist/kairo-linux-x64
	go build -trimpath -ldflags "-s -w" -o dist/kairo-linux-x64/kairo .
	cp -r app/build/linux/x64/release/bundle dist/kairo-linux-x64/kairo-app
	cp scripts/install.sh scripts/kairo-app.desktop scripts/keyd-kairo.conf README.md SETUP.md dist/kairo-linux-x64/
	tar -C dist -czf dist/kairo-$(VERSION)-linux-x64.tar.gz kairo-linux-x64
	cp app/build/app/outputs/flutter-apk/app-release.apk dist/kairo-$(VERSION).apk
	cd dist && sha256sum kairo-$(VERSION)* > SHA256SUMS

test:
	go test ./...
	cd app && flutter test

.PHONY: release desktop-build build install run vet models hotkey clean desktop apk test
