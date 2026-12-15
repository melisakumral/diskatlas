# syntax=docker/dockerfile:1
FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/diskatlas ./cmd/diskatlas

FROM alpine:3.25
RUN adduser -D -H -u 10001 diskatlas
COPY --from=build /out/diskatlas /usr/local/bin/diskatlas
USER diskatlas
EXPOSE 7979
# Inside the container the dashboard must listen on all interfaces; publish
# the port on the host loopback only (see deploy/docker-compose.yml).
# Mount the folder to inspect read-only at /data.
ENTRYPOINT ["diskatlas"]
CMD ["serve", "-addr", "0.0.0.0:7979", "-allow-remote", "/data"]
