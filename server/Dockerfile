FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/harmony .

FROM alpine:3.20
RUN adduser -D -u 10001 harmony \
 && mkdir -p /app/data \
 && chown harmony:harmony /app/data
WORKDIR /app
COPY --from=build /out/harmony ./harmony
# Catalog data is never baked into the image. Either mount the pipeline's
# exports at /app/data (docker compose does this), or set DATA_ARCHIVE_URL
# + DATA_ARCHIVE_SHA256 (+ DATA_ARCHIVE_TOKEN for private storage) and the
# server downloads, verifies and extracts them into /app/data at startup.
ENV PORT=8080 \
    FEATURES_PATH=data/features.json \
    VECTORS_PATH=data/vectors.bin \
    CLUSTERS_PATH=data/clusters.json \
    NORMALIZATION_PATH=data/normalization.json \
    GOMEMLIMIT=380MiB
USER harmony
EXPOSE 8080
# /health is liveness (up as soon as the port is bound); /ready turns 200
# once the catalog has loaded.
HEALTHCHECK --interval=10s --timeout=3s --start-period=180s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/ready || exit 1
CMD ["./harmony"]
