FROM golang:latest AS build

ARG GUACSCALE_VERSION

WORKDIR /work

COPY main.go main.go
COPY cmd/ cmd/
COPY go.* ./

COPY dist/ dist/

RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X tailscale.com/version.shortStamp=1.102.4 -X tailscale.com/version.longStamp=1.102.4-Guacscale-${GUACSCALE_VERSION}" main.go

FROM scratch

ENV PATH=/

LABEL maintainer=github.com/lucarickli
LABEL org.opencontainers.image.source=https://github.com/lucarickli/guacscale

COPY --from=build /work/main guacscale

EXPOSE 3000

ENTRYPOINT [ "/guacscale" ]
CMD [ "serve" ]
