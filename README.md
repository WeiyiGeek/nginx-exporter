## nginx_exporter

Scrape and analyze Nginx/Openresty stub_status modules result.

基于 golang 实现解析 nginx、openresty 单实例或集群化部署中 stub_status 模块连接状态页面监控指标生成，支持 1:N 与 Basic 认证。

使用说明：

```bash
# 克隆代码
git clone https://github.com/WeiyiGeek/nginx-exporter.git
cd nginx-exporter

# 方式1.在golang运行环境中直接运行
go run ./main.go
Nginx Exporter is running on 0.0.0.0:8080
Probe endpoint: /probe?module=<nginx>&target=<status-url>[&auth=base64 encode]
Example: /probe?module=nginx&target=http://localhost/nginx_status
Example: /probe?module=nginx&target=http[s]://localhost/nginx_status&auth=base64

# 方式2.构建镜像&上传私有Harbor
docker build -t harbor.weiygeek.top/library/nginx_exporter:v1.0 .
docker push harbor.weiygeek.top/library/nginx_exporter:v1.0

# Basic 认证文件生成 nginx 使用
printf "monitor:$(openssl passwd -apr1 123456)\n" >> auth.htpasswd
monitor:$apr1$r8eV0aee$JK8EiwvuSb3ZksEf07P6n/
# 认证账号:密码生成 base64 nginx=exporter 使用
echo -n "monitor:123456" | base64
bW9uaXRvcjoxMjM0NTY=

# 请求样例
# module ：默认 nginx 
# target ：nginx 站点以及配置的 stub_status 目录url
# auth ：base64 编码的 basic 认证
curl http://10.20.172.213:8080/probe?module=nginx&target=https://192.168.10.199/status&auth=bW9uaXRvcjoxMjM0NTY=
```
