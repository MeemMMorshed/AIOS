FROM node:24-bookworm-slim@sha256:57701ab7c5e907b8a28c043c4ae5dad66156fc2016bc05602f07d688cf2c0202 AS dashboard
WORKDIR /src/dashboard
COPY dashboard/package.json dashboard/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY dashboard/ ./
RUN npm run build

FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS runtime
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY benchmarks/ benchmarks/
RUN go build -trimpath -buildvcs=false -ldflags=-buildid= -o /out/ ./cmd/...

FROM scratch
ARG VCS_REF=unknown
LABEL org.opencontainers.image.title="AIOS" \
      org.opencontainers.image.source="https://github.com/MeemMMorshed/AIOS" \
      org.opencontainers.image.revision=$VCS_REF
COPY --from=runtime /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=runtime /out/ /usr/local/bin/
COPY --from=dashboard /src/dashboard/dist/ /app/dashboard/
USER 65532:65532
WORKDIR /app
EXPOSE 7400
HEALTHCHECK --interval=5s --timeout=3s --start-period=10s --retries=12 CMD ["/usr/local/bin/aioshealth"]
ENTRYPOINT ["/usr/local/bin/aiosweb"]
CMD ["--assets", "/app/dashboard"]
