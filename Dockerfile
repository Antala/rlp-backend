# syntax=docker/dockerfile:1

# Build on the builder's own platform and cross-compile, so a multi-arch build needs no emulation.
FROM --platform=$BUILDPLATFORM golang:1.27.5@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /source
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags='-s -w' -o /out/rlp-backend ./cmd/rlp-backend \
	&& mkdir /out/data

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /out/rlp-backend /rlp-backend
# A new volume mounted at /data takes this directory's owner, so the server can write to it.
COPY --from=build --chown=65532:65532 --chmod=700 /out/data /data
ENV RLP_DATA=/data RLP_LISTEN=:8080 RLP_ADMIN_LISTEN=:8081
USER 65532:65532
EXPOSE 8080 8081
ENTRYPOINT ["/rlp-backend"]
CMD ["serve"]
