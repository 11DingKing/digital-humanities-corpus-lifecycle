FROM golang:1.24.0-bookworm AS build
WORKDIR /workspace
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/corpus-server ./cmd/server

FROM golang:1.24.0-bookworm
WORKDIR /workspace
COPY --from=build /go/pkg/mod /go/pkg/mod
COPY --from=build /root/.cache/go-build /root/.cache/go-build
COPY --from=build /workspace/go.mod /workspace/go.sum ./
COPY --from=build /workspace/migrations ./migrations
COPY --from=build /workspace/internal ./internal
COPY --from=build /workspace/cmd ./cmd
COPY --from=build /out/corpus-server /usr/local/bin/corpus-server
ENV CORPUS_ADDR=:8080 CORPUS_DATABASE_PATH=/data/corpus.db GOTOOLCHAIN=local
VOLUME ["/data"]
EXPOSE 8080
HEALTHCHECK --interval=2s --timeout=2s --start-period=3s --retries=10 CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["corpus-server"]
