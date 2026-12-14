FROM golang:1.22-alpine AS build
WORKDIR /app
COPY go.mod ./
COPY *.go ./
COPY src ./src
RUN go test ./... && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /balanceador .

FROM alpine:latest
RUN apk add --no-cache ca-certificates
COPY --from=build /balanceador /usr/local/bin/balanceador
USER 65532:65532
EXPOSE 8090
ENTRYPOINT ["/usr/local/bin/balanceador"]
