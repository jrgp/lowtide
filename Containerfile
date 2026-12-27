# Lowtide's production image. Build with either tool from the repository root:
#
#   podman build -f Containerfile -t lowtide .
#   docker buildx build -f Containerfile -t lowtide .
#
# The server uses modernc.org/sqlite, a pure-Go SQLite, so it builds with CGO disabled
# into a static binary. The build stage therefore runs on the build machine's own
# architecture and cross-compiles for the target one, with no emulation.

ARG GO_VERSION=1.26

FROM --platform=$BUILDPLATFORM docker.io/library/golang:${GO_VERSION}-trixie AS build
# Python, Pillow, SoX and LAME generate the game's sprite sheets and sounds, and Brotli
# compresses the WASM client; they stay in this stage.
RUN apt-get update \
	&& apt-get install -y --no-install-recommends python3 python3-venv sox libsox-fmt-base lame brotli \
	&& rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY tools/assetgen/requirements.txt tools/assetgen/requirements.txt
RUN python3 -m venv /opt/assetgen \
	&& /opt/assetgen/bin/pip install --no-cache-dir -r tools/assetgen/requirements.txt
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG TARGETOS=linux
ARG TARGETARCH
# The Makefile builds the WASM client and assets, embeds them, then builds the server for
# the target platform. Its WASM step sets GOOS=js GOARCH=wasm itself.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
	CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH make PYTHON=/opt/assetgen/bin/python build/lowtide \
	&& mkdir -p /out/data /out/licenses/art /out/licenses/fonts \
	&& cp build/lowtide /out/lowtide \
	&& cp LICENSE /out/licenses/ \
	&& cp art/CREDITS.md /out/licenses/art/ && cp art/licenses/*.txt /out/licenses/art/ \
	&& cp internal/client/fonts/OFL-*.txt /out/licenses/fonts/
# The license and notice files of Go and of every module compiled into the server or the
# WASM client it serves. A module without a license file fails the build.
RUN --mount=type=cache,target=/go/pkg/mod \
	set -e; \
	mkdir -p /out/licenses/go/go; \
	cp "$(go env GOROOT)/LICENSE" "$(go env GOROOT)/PATENTS" /out/licenses/go/go/; \
	{ \
		GOOS=$TARGETOS GOARCH=$TARGETARCH go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/server; \
		GOOS=js GOARCH=wasm go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/client; \
	} | sort -u | while read -r module dir; do \
		mkdir -p "/out/licenses/go/$module"; \
		found=$(find "$dir" -maxdepth 1 -type f \( -iname 'LICEN[CS]E*' -o -iname 'COPYING*' -o -iname 'NOTICE*' -o -name PATENTS \) \
			-exec cp {} "/out/licenses/go/$module/" \; -print); \
		[ -n "$found" ] || { echo "no license file for $module" >&2; exit 1; }; \
	done

# Distroless static: CA certificates for Discord, tzdata and a nonroot user, and no shell
# or package manager.
FROM gcr.io/distroless/static-debian13:nonroot
LABEL org.opencontainers.image.title="Lowtide" \
	org.opencontainers.image.description="A free, open-source monster RPG played in the browser, alone or with friends" \
	org.opencontainers.image.licenses="MIT AND CC-BY-SA-4.0 AND CC-BY-SA-3.0 AND CC-BY-3.0 AND OGA-BY-3.0 AND CC0-1.0 AND OFL-1.1" \
	org.opencontainers.image.source="https://github.com/jrgp/lowtide"
COPY --from=build /out/lowtide /usr/local/bin/lowtide
# Lowtide's MIT license, the artwork credits and licenses, the font licenses, and in go/
# the licenses of Go and the Go modules compiled into the game. The game also serves the
# credits and its own and the fonts' licenses at /credits.
COPY --from=build /out/licenses /usr/share/doc/lowtide
# Everything Lowtide writes, the SQLite database and its WAL and shared-memory files, is
# in /data. Mount a host directory owned by 65532:65532 there.
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
EXPOSE 8080
STOPSIGNAL SIGTERM
# Configuration comes from the environment, such as Compose's env_file. The arguments are
# the command, so tools run the same way, e.g. `players -db /data/lowtide.db`.
ENTRYPOINT ["/usr/local/bin/lowtide"]
CMD ["-addr", ":8080", "-db", "/data/lowtide.db"]
