# syntax=docker/dockerfile:1

# ---- build stage ----
FROM golang:1.26 AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
ARG COMMIT=none

# Static, trimmed binary. CGO off => runs on distroless/static.
# -X paths target the main.version / main.commit vars in cmd/registry/main.go,
# which serve passes to observability.Metrics.SetBuildInfo (build_info gauge).
RUN CGO_ENABLED=0 GOOS=linux go build \
      -trimpath \
      -ldflags="-s -w \
        -X 'main.version=${VERSION}' \
        -X 'main.commit=${COMMIT}'" \
      -o /out/registry ./cmd/registry

# ---- runtime stage ----
FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/registry /usr/local/bin/registry
USER nonroot:nonroot
EXPOSE 8080 9090
ENTRYPOINT ["/usr/local/bin/registry"]
CMD ["serve"]
