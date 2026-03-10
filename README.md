# jokeweb

一个用 Go + Gin 写的极简网页服务。页面打开时会默认请求一次笑话，后端直接调用上游聊天补全接口，同时显示模型、耗时、`prompt_tokens`、`completion_tokens`、`total_tokens`，并支持展开查看 `Thinking`。

## 文件说明

- `main.go`：Gin 服务入口。
- `templates/index.html`：极简前端页面。
- `config.yaml`：上游接口地址、密钥、模型、提示词等配置。
- `build.sh`：构建 Linux 可执行文件。

## 配置

程序启动时会读取 `config.yaml`。查找顺序是：

1. 当前工作目录下的 `config.yaml`
2. 可执行文件所在目录下的 `config.yaml`
3. 可执行文件上一级目录下的 `config.yaml`

示例配置：

```yaml
api:
  url: "https://openrouter.ai/api/v1/chat/completions"
  api_key: "your-api-key"
  model: "openrouter/free"
  prompt: "写一句关于程序员的笑话"
  timeout_seconds: 45
  max_retries: 2
```

其中 `prompt` 就是每次请求发送给模型的提示词，直接改这里即可。

## 本地运行

直接用 Go 运行：

```bash
go run . 
```

默认监听端口是 `8080`，打开 `http://localhost:8080`。

也可以传端口参数，例如监听 `16666`：

```bash
go run . 16666
```

然后打开 `http://localhost:16666`。

如果你更想用环境变量，也支持：

```bash
PORT=16666 go run .
```

命令行参数优先级高于 `PORT` 环境变量。

## 构建 Linux 可执行文件

执行：

```bash
mkdir -p .gocache
GOCACHE=$PWD/.gocache bash build.sh
```

构建产物会输出到：

```bash
dist/jokeweb
```

同时会复制一份 `config.yaml` 到 `dist/config.yaml`。

## 运行构建后的程序

默认端口：

```bash
./dist/jokeweb
```

指定端口 `16666`：

```bash
./dist/jokeweb 16666
```

也可以用环境变量：

```bash
PORT=16666 ./dist/jokeweb
```

## 接口

- `GET /`：页面入口。
- `GET /api/joke`：调用上游聊天补全接口，返回笑话和元信息。

返回示例：

```json
{
  "joke": "为什么程序员总分不清万圣节和圣诞节？因为 Oct 31 == Dec 25。",
  "model": "nvidia/nemotron-nano-9b-v2:free",
  "elapsed_ms": 1234,
  "thinking": "......",
  "prompt_tokens": 18,
  "completion_tokens": 127,
  "total_tokens": 145
}
```

## 注意事项

- `config.yaml` 中需要提供可用的 `api_key`。
- 服务依赖外部模型服务可访问。
- 如果上游 provider 短暂失败，后端会自动重试一次。
- `Thinking` 字段是否返回，取决于上游模型响应内容。
- `6666`、`6667` 这类端口会被浏览器直接拦截并报 `ERR_UNSAFE_PORT`，不要用于网页访问；建议使用 `8080`、`8088`、`8888` 或 `16666`。
