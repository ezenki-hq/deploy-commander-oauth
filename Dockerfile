FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend
WORKDIR /src
COPY package.json package-lock.json ./
COPY web/installer/package.json web/installer/package.json
COPY web/manager/package.json web/manager/package.json
RUN npm ci
COPY web ./web
RUN npm run build --workspace @deploy-commander/oauth-manager-interface

FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS build
WORKDIR /src
ARG TARGETOS
ARG TARGETARCH
RUN apk add --no-cache ca-certificates
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /src/internal/httpserver/assets ./internal/httpserver/assets
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/oauth-server ./cmd/server \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/oauth-recurring ./cmd/recurring

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/oauth-server /oauth-server
COPY --from=build /out/oauth-recurring /oauth-recurring
EXPOSE 8080 8081 8082
ENTRYPOINT ["/oauth-server"]
