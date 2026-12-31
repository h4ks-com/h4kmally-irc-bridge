FROM golang:latest AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /sigmally-bridge .

FROM alpine:3.25
RUN apk add --no-cache ca-certificates
COPY --from=build /sigmally-bridge /usr/local/bin/sigmally-bridge
ENTRYPOINT ["sigmally-bridge"]
