FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/harmony .

FROM alpine:3.20
RUN adduser -D -u 10001 harmony
WORKDIR /app
COPY --from=build /out/harmony ./harmony
# Catalog data is not baked into the image: mount the pipeline's exports
# (features.json, vectors.bin, clusters.json, normalization.json) at
# /app/data, e.g. `-v ./server/data:/app/data:ro`.
ENV PORT=8080 \
    FEATURES_PATH=data/features.json \
    VECTORS_PATH=data/vectors.bin \
    CLUSTERS_PATH=data/clusters.json \
    NORMALIZATION_PATH=data/normalization.json
USER harmony
EXPOSE 8080
# Loading 1.1M tracks takes several seconds, hence the start period.
HEALTHCHECK --interval=10s --timeout=3s --start-period=60s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/health || exit 1
CMD ["./harmony"]
