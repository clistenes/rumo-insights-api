FROM golang:1.27.4-alpine3.24 AS dev
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
EXPOSE 8080
CMD ["go", "run", "-tags", "rumo_demo", "./cmd/api"]

FROM dev AS build
RUN CGO_ENABLED=0 go build -trimpath -o /bin/rumo-api ./cmd/api

FROM alpine:3.24 AS production
RUN apk add --no-cache ca-certificates
COPY --from=build /bin/rumo-api /usr/local/bin/rumo-api
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/rumo-api"]
