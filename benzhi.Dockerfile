FROM golang:1.24.0-bookworm
WORKDIR /workspace
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ENV GOTOOLCHAIN=local CORPUS_ADDR=:8080 CORPUS_DATABASE_PATH=/tmp/corpus.db
RUN go build ./... && go test ./... -count=1
ENTRYPOINT ["go", "run", "./cmd/server"]
