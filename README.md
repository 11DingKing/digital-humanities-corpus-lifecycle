# Digital Humanities Corpus Lifecycle

一个面向外国文学与区域国别研究团队的生产级 Go 后端。系统把原始馆藏与田野材料、权利授权、文本版本、多层标注、复核、长时分析、可引用结论和撤回审计连接为同一条可追溯谱系。

## 主要能力

- 资料管理员创建征集批次并幂等导入来源材料。
- 研究者登记授权、冻结可研究版本并提交计算任务。
- 标注人员在配额和截止时间内领取、提交多层标注。
- 伦理审查者裁决冲突、隔离到期材料并撤回受影响结论。
- worker 使用持久化租约、检查点、有限重试和退避恢复长时任务。
- 所有关键动作记录操作者、请求、对象和结果审计。

## 本地运行

```sh
cp .env.example .env
go run ./cmd/server
curl http://localhost:8080/healthz
curl http://localhost:8080/readyz
```

首次启动会应用 `migrations/` 中的版本化 SQL，并创建四个本地演示角色。生产部署必须通过 `CORPUS_BOOTSTRAP_PASSWORD` 覆盖演示口令。

## 验证

```sh
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
go build ./...
```

Dockerfile 的入口是实际存在的 `cmd/server`，数据卷位于 `/data`。
