FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS go-deps
WORKDIR /src
RUN apk add --no-cache ca-certificates
COPY go.mod go.sum ./
RUN go mod download
COPY . .

FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend
WORKDIR /src
COPY package.json package-lock.json ./
COPY web/installer/package.json web/installer/package.json
COPY web/manager/package.json web/manager/package.json
RUN npm ci
COPY web ./web
RUN npm run build --workspace @deploy-commander/oauth-manager-interface

FROM go-deps AS build-recurring
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/oauth-recurring ./cmd/recurring

FROM go-deps AS build-server
ARG TARGETOS
ARG TARGETARCH
COPY --from=frontend /src/internal/httpserver/assets ./internal/httpserver/assets
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/oauth-server ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot AS runtime-base
COPY --from=go-deps /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/

FROM runtime-base AS recurring
COPY --from=build-recurring /out/oauth-recurring /oauth-recurring
CMD ["/oauth-recurring"]

FROM runtime-base AS server
COPY --from=build-server /out/oauth-server /oauth-server
EXPOSE 8080 8081 8082
CMD ["/oauth-server", "serve"]
