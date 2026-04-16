# 第一阶段：编译阶段
FROM golang:1.26.1-alpine AS builder

# 设置工作目录
WORKDIR /app

# 设置Go环境变量
ENV GO111MODULE=on \
    CGO_ENABLED=0 \
    GOOS=linux \
    GOARCH=amd64 \
    GOPROXY=https://goproxy.cn,direct

# 复制源代码及go mod和sum文件
COPY . ./

# 下载依赖
RUN go mod download

# 编译应用
RUN go build -ldflags="-s -w" -o /app/main .

# 第二阶段：运行阶段
FROM alpine:3.23.3

# 安装CA证书（用于HTTPS请求）
RUN sed -i 's/dl-cdn.alpinelinux.org/mirror.tuna.tsinghua.edu.cn/g' /etc/apk/repositories \
    && apk update \
    && apk --no-cache add ca-certificates tzdata curl \
    && addgroup -g 1000 -S app \ 
    && adduser -u 1000 -S app -G app

# 设置工作目录
WORKDIR /app

ENV TZ=Asia/Shanghai

# 从builder阶段复制编译好的二进制文件
COPY --from=builder --chown=app:app /app/main .

# 如果需要配置文件，可以复制
# COPY --from=builder /app/config.yaml .

# 切换到非root用户
USER app

# 暴露端口（根据你的应用修改）
EXPOSE 8080

# 运行应用
CMD ["./main"]
