FROM golang:1.26.12-alpine AS build
ARG SOURCE_REVISION
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X github.com/Ploos-AS/Ploos-Commerce/internal/buildinfo.SourceRevision=${SOURCE_REVISION}" -o /ploos-portal ./cmd/ploos-portal \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X github.com/Ploos-AS/Ploos-Commerce/internal/buildinfo.SourceRevision=${SOURCE_REVISION}" -o /ploos-commerce ./cmd/ploos-commerce

FROM alpine:3.23
RUN apk add --no-cache ca-certificates \
 && addgroup -S portal && adduser -S -G portal portal \
 && mkdir /catalog && chown portal:portal /catalog
WORKDIR /app
COPY --from=build /ploos-portal /ploos-commerce /usr/local/bin/
COPY assets/branding/ploos-commerce.png assets/branding/ploos-commerce.png
USER portal
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/ploos-portal"]
