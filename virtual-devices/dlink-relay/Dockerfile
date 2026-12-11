FROM golang:1.25-alpine AS build
WORKDIR /src
COPY main.go ./main.go
RUN CGO_ENABLED=0 go build -trimpath -o /out/dlink-relay ./main.go

FROM bluenviron/mediamtx:1.21.1-ffmpeg
COPY --from=build /out/dlink-relay /usr/local/bin/dlink-relay
ENTRYPOINT ["/usr/local/bin/dlink-relay"]
