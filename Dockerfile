FROM golang:1.26.11-bookworm AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY main.go ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /faadb .

FROM scratch
COPY --from=build /faadb /faadb
EXPOSE 8080
ENTRYPOINT ["/faadb"]
CMD ["server", "--db", "/data/faa_reg.sqlite"]
