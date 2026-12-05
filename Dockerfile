FROM golang:1.25.5-alpine AS build
WORKDIR /src
RUN --mount=type=bind,target=/src \
    --mount=type=tmpfs,target=/tmp \
    --mount=type=secret,id=build_ca,target=/run/secrets/build_ca \
    --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    if [ -f /run/secrets/build_ca ]; then export SSL_CERT_FILE=/run/secrets/build_ca; fi; \
    CGO_ENABLED=0 go build -trimpath -mod=readonly -o /bin/ ./cmd/...

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /bin/edgesync /bin/edgesync-api /bin/edgesync-migrate /usr/local/bin/
USER 65532:65532
EXPOSE 8080
CMD ["/usr/local/bin/edgesync-api"]
