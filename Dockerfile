FROM golang:1.26.11-bookworm AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY Makefile ./
COPY main.go ./
COPY cmd ./cmd
COPY internal ./internal

ARG VERSION
ARG BUILD_DATE
ARG COPYRIGHT_DATE
ARG DEBUG_SYMBOLS=0
RUN CGO_ENABLED=0 make compile OUTPUT=/faadb

FROM scratch
COPY --from=build /faadb /faadb
EXPOSE 8080
ENTRYPOINT ["/faadb"]
CMD ["server", "--db", "/data/faa_reg.sqlite"]
