# tenantkit: generated, do not edit
# Build from the repository root: docker build -f api/Dockerfile .
FROM golang:1.27.4-trixie@sha256:0265811751813d84b20ece57dc7af6c2f9832595c5e8dc3d138f05aca9f9bf28 AS build
ENV GOTOOLCHAIN=local CGO_ENABLED=0
WORKDIR /src
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/webhooks-mcp-api ./api/cmd/webhooks-mcp-api \
 && mkdir /out/data

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
LABEL org.opencontainers.image.source="https://github.com/davcs86/webhooks-mcp"
COPY --from=build /out/webhooks-mcp-api /webhooks-mcp-api
COPY --from=build --chown=10001:10001 /out/data /data
USER 10001:10001
ENV DATA_DIR=/data
VOLUME /data
EXPOSE 8080 9100 9101
ENTRYPOINT ["/webhooks-mcp-api"]
CMD ["serve"]
