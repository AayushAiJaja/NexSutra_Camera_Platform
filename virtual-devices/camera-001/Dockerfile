FROM alpine:3.22
RUN apk add --no-cache ffmpeg font-dejavu
COPY publish.sh /publish.sh
COPY reject-rtsp-url-userinfo.sh /reject-rtsp-url-userinfo.sh
COPY healthcheck.sh /healthcheck.sh
ENTRYPOINT ["/bin/sh", "/publish.sh"]
