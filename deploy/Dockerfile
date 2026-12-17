# SoundIsle 应用容器：Go 服务 + 常驻 mpv。
# 蓝牙与音频服务由宿主机提供（BlueZ / pipewire-pulse），容器只连接其接口。
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
RUN CGO_ENABLED=0 go build -o /out/soundisle ./cmd/soundisle

FROM alpine:3.21
RUN apk add --no-cache mpv dbus-libs && \
    adduser -D -H -u 1200 audioapp && \
    mkdir -p /music /run/mpv /var/lib/soundisle && \
    chown audioapp /run/mpv /var/lib/soundisle
COPY --from=build /out/soundisle /usr/local/bin/soundisle
USER audioapp
ENV PULSE_SERVER=unix:/run/audio/native
EXPOSE 8410
ENTRYPOINT ["/usr/local/bin/soundisle"]
CMD ["-music", "/music", "-state", "/var/lib/soundisle", \
     "-mpv-socket", "/run/mpv/mpv.sock", "-addr", "0.0.0.0:8410"]
