# dashhome backend — the Go API.
#
# Two stages:
#   go       — Go builds the static binary
#   final    — small image carrying just the binary
#
# The frontend is a separate image (frontend/Dockerfile: nginx serves the
# built React app and proxies /api/ to this service). The binary still
# serves frontend/dist when it happens to sit next to it (local dev via
# `make run`); without it the API keeps working and non-API paths answer
# a JSON 404 (see api.ServeStatic).

# --- go: build the static binary -------------------------------------------
FROM golang:1.26-alpine AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/dashhome ./cmd/dashhome

# --- final: runtime ---------------------------------------------------------
FROM alpine:3.22
WORKDIR /app
# The Immich image route transcodes a HEIC/HEIF original to JPEG with the
# magick CLI (the libheif delegate — the browser cannot decode HEIC), and
# the Immich video route plays the browser-decodable H.264/MP4 subset
# natively while transcoding the rest (HEVC and the common encodings)
# once to H.264/MP4 with the ffmpeg/ffprobe CLIs: the runtime image ships
# imagemagick and ffmpeg for them. The binary itself stays the
# CGO_ENABLED=0 static build from the go stage above.
RUN apk add --no-cache imagemagick libheif libjpeg-turbo libpng ffmpeg
COPY --from=go /out/dashhome ./dashhome
RUN addgroup -S dashhome && adduser -S -G dashhome dashhome \
    && mkdir -p /app/data \
    && chown -R dashhome:dashhome /app
USER dashhome
ENV PORT=3000
EXPOSE 3000
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -qO- "http://127.0.0.1:${PORT}/healthz" >/dev/null 2>&1 || exit 1
CMD ["/app/dashhome"]
