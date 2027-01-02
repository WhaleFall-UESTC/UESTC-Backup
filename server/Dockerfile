FROM golang:1.26-alpine AS build
WORKDIR /src
# 服务器本地构建在国内网络下需要换模块代理，CI 不传参走默认
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
COPY go.mod go.sum ./
RUN go mod download
# 构建时 Go 会把建表脚本嵌入可执行文件，运行镜像无需另放一份 SQL
COPY *.go schema.sql ./
RUN CGO_ENABLED=0 go build -trimpath -o /bkserver .

FROM scratch
COPY --from=build /bkserver /bkserver
# 挂载的 /data 需允许该用户写入，/certs 下的证书和私钥只需可读
USER 65532:65532
EXPOSE 8443
ENTRYPOINT ["/bkserver", "-addr", ":8443", "-data", "/data", "-cert", "/certs/server.crt", "-key", "/certs/server.key"]
