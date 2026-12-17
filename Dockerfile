FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/api ./apps/api/cmd/api \
    && CGO_ENABLED=0 go build -trimpath -o /out/worker ./apps/worker/cmd/worker \
    && CGO_ENABLED=0 go build -trimpath -o /out/migrate ./apps/api/cmd/migrate

FROM debian:bookworm-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl \
    && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/ /usr/local/bin/
COPY migrations /migrations
USER nobody
WORKDIR /
