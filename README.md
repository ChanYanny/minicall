# minicall

一个极简的 Go 命令行工具：把一个问题一次性发送给任意 OpenAI 兼容的 Chat Completions 接口，打印模型回答。

## 特性

- 单次请求（非流式），输出模型返回的文本内容
- 通过环境变量配置 Base URL、API Key 和模型，不绑定特定厂商
- 基于 `context` 的超时控制与信号中断处理（Ctrl+C 可取消请求）
- 请求失败时输出 HTTP 状态码与响应摘要，便于排查

## 环境要求

- Go 1.18+

## 配置

运行前需要设置以下环境变量：

| 变量 | 说明 | 示例 |
| --- | --- | --- |
| `LLM_BASE_URL` | OpenAI 兼容接口的基础地址（不含 `/chat/completions`） | `https://api.deepseek.com` |
| `LLM_API_KEY` | 接口密钥 | `sk-...` |
| `LLM_MODEL` | 使用的模型名称 | `deepseek-flash` |

```bash
export LLM_BASE_URL="https://api.deepseek.com"
export LLM_API_KEY="sk-..."
export LLM_MODEL="deepseek-flash"
```

## 使用

```bash
# 直接运行
make run QUESTION="用一句话解释什么是反向代理"

# 指定问题运行
go run ./cmd/minicall "解释一下 Go 的 context 包"

# 构建后运行
make build
./bin/minicall "Hello, world!"
```

## 项目结构

```
cmd/minicall/        # 入口：参数解析、配置加载、请求编排
internal/llm/        # LLM 请求/响应类型与 OpenAI 兼容解码
internal/transport/  # HTTP 客户端与 RoundTripper
```

## 开发

```bash
make build   # 编译到 bin/minicall
make test    # 运行测试
make run     # 以 QUESTION 变量作为问题运行
```

## License

[MIT](LICENSE)
