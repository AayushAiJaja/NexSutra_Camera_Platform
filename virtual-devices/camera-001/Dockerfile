FROM alpine:3.22
RUN apk add --no-cache ffmpeg font-dejavu
COPY publish.sh /publish.sh
ENTRYPOINT ["/bin/sh", "/publish.sh"]
