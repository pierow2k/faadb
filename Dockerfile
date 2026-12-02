# syntax=docker/dockerfile:1
ARG GO_VERSION=1.26.11
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-bookworm AS source
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY Makefile ./
COPY main.go ./
COPY cmd ./cmd
COPY internal ./internal

FROM source AS snapshot
# Keep this stage independent of TARGETARCH so both images share one import.
RUN CGO_ENABLED=0 make compile OUTPUT=/faadb \
    && mkdir -p /data \
    && /faadb update --db /data/faa_reg.sqlite

FROM source AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION
ARG BUILD_DATE
ARG COPYRIGHT_DATE
ARG DEBUG_SYMBOLS=0
RUN CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" make compile OUTPUT=/faadb

FROM scratch
COPY --from=build /faadb /faadb
COPY --from=snapshot --chmod=0444 /data/faa_reg.sqlite /data/faa_reg.sqlite
EXPOSE 8080
ENTRYPOINT ["/faadb"]
CMD ["server", "--db", "/data/faa_reg.sqlite"]
