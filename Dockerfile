FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/web-wol ./cmd/web-wol && mkdir /out/data

FROM gcr.io/distroless/static-debian13:nonroot
LABEL org.opencontainers.image.source=https://github.com/dth0/web-wol
LABEL org.opencontainers.image.licenses=MIT
COPY --from=build /out/web-wol /web-wol
COPY --from=build --chown=65532:65532 /out/data /data
COPY LICENSE /LICENSE
USER 65532:65532
ENV WOL_ADDR=:8980 WOL_DB=/data/web-wol.db
EXPOSE 8980
VOLUME /data
ENTRYPOINT ["/web-wol"]
