# Cross-compile on the build machine, so no target-platform emulation is needed.
FROM --platform=$BUILDPLATFORM golang:latest AS build

ARG TARGETOS TARGETARCH

WORKDIR /work

COPY go.* ./
COPY main.go main.go
COPY cmd/ cmd/
COPY dist/ dist/

RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w" -o guacscale .

FROM scratch

ENV PATH=/

LABEL maintainer=github.com/lucarickli
LABEL org.opencontainers.image.source=https://github.com/lucarickli/guacscale

COPY --from=build /work/guacscale guacscale

EXPOSE 3000

ENTRYPOINT [ "/guacscale" ]
CMD [ "serve" ]
