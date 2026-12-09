FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd/ploos-portal ./cmd/ploos-portal
COPY internal/portal ./internal/portal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /ploos-portal ./cmd/ploos-portal

FROM alpine:3.23
RUN addgroup -S portal && adduser -S -G portal portal
WORKDIR /app
COPY --from=build /ploos-portal /usr/local/bin/ploos-portal
COPY assets/branding/ploos-commerce.png assets/branding/ploos-commerce.png
USER portal
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/ploos-portal"]
