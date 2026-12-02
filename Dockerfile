# Build: image Go yang sama dengan scripts/go.sh (dipin lewat digest; jaga agar tetap sinkron).
# golang:1.26-bookworm, go1.26.11 linux/amd64
FROM golang@sha256:ea47ee45f1284d60f9cc09cb2c3bb4f508c256b640bd8bb30342ff13d1adcb52 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
# Biner statis: runtime berupa scratch tanpa shell atau libc.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate

FROM scratch
COPY --from=build /out/api /api
COPY --from=build /out/migrate /migrate
# Pengguna non-root tanpa entri passwd (scratch tidak punya /etc/passwd).
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=5s --timeout=4s --retries=10 CMD ["/api", "-healthcheck"]
ENTRYPOINT ["/api"]
