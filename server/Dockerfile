FROM golang:1.22-alpine AS build
WORKDIR /app
COPY go.mod ./
COPY main.go ./
RUN go build -o recommender .

FROM alpine:3.19
WORKDIR /app
COPY --from=build /app/recommender ./recommender
COPY data ./data
ENV PORT=8080
ENV FEATURES_PATH=data/features.json
EXPOSE 8080
CMD ["./recommender"]
