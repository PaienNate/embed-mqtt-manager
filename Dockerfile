# Demo image: the embedded mochi-mqtt broker, the MQTT console and a sample
# publisher all live in one static binary. mqttui/web/dist is committed, so the
# image does not need a Node build stage.
FROM golang:1.25-alpine AS build

# The build needs a Go module proxy that is reachable from the build machine.
# Override with `--build-arg GOPROXY=https://proxy.golang.org,direct` if needed.
ARG GOPROXY=https://goproxy.cn,direct
ENV GOPROXY=${GOPROXY} GOTOOLCHAIN=local

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w" -o /out/mqttui-demo ./demo

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -u 10001 app

COPY --from=build /out/mqttui-demo /usr/local/bin/mqttui-demo

RUN mkdir -p /data && chown app:app /data
USER app

ENV MQTTUI_ADDR=0.0.0.0:8099 \
    MQTT_BROKER_ADDR=0.0.0.0:1883 \
    DATA_DIR=/data

EXPOSE 8099 1883
VOLUME ["/data"]

# If MQTTUI_ADDR is changed, override the health check as well.
HEALTHCHECK --interval=15s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8099/mqttui/api/version >/dev/null || exit 1

ENTRYPOINT ["/usr/local/bin/mqttui-demo"]
