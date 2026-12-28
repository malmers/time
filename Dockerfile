FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod *.go ./
COPY static ./static
RUN go vet ./... && go test ./... && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /clock .

FROM scratch
COPY --from=build /clock /clock
USER 65534:65534
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s CMD ["/clock", "healthcheck"]
ENTRYPOINT ["/clock"]
