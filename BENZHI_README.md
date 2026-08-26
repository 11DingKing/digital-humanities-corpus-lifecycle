# 数字人文语料生命周期服务

本仓库提供面向外国文学与区域国别研究团队的语料协作后端，覆盖材料征集、授权、文本版本、标注复核、计算任务和研究结论生命周期。

## 构建

要求 Go 1.24，执行 `go build ./...`。

## 运行

复制 `.env.example` 中所需配置后执行 `go run ./cmd/server`。默认监听 `:8080`，数据写入 `.data/corpus.db`。

## 测试

执行 `go test ./... -count=1`；竞态检查执行 `go test -race ./... -count=1`。

## Docker

执行 `./build_benzhi_docker.sh` 构建镜像，容器默认运行 HTTP 服务并暴露 8080 端口。
