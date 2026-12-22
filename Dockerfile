# syntax=docker/dockerfile:1
FROM golang:1.25-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN go build -trimpath -ldflags="-s -w" -o /musitify ./cmd/musitify

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /musitify /musitify
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/musitify"]
