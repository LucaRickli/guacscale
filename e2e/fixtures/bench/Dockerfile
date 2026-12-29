FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod main.go ./
RUN CGO_ENABLED=0 go build -trimpath -o /bench .

FROM scratch
COPY --from=build /bench /bench
ENTRYPOINT ["/bench"]
