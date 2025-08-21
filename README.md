# GitLab 项目迁移工具

这是一个用于将项目从一个 GitLab 实例迁移到另一个 GitLab 实例的工具。支持迁移项目代码、项目描述、可见性设置以及 Webhooks。

## 功能特性

- 将项目从源 GitLab 实例迁移到目标 GitLab 实例
- 支持迁移单个组或所有可访问的项目
- 自动创建目标命名空间（组）
- 迁移项目 Webhooks（注意：Secret Token 无法迁移，需要手动重新设置）
- 检查重复迁移，避免重复导入项目

## 使用方法

### 环境变量配置

在运行程序前，需要设置以下环境变量：

```bash
export SOURCE_GITLAB_URL="https://源GitLab地址"
export SOURCE_GITLAB_TOKEN="源GitLab的Personal Access Token"
export TARGET_GITLAB_URL="https://目标GitLab地址"
export TARGET_GITLAB_TOKEN="目标GitLab的Personal Access Token"
export TARGET_PREFIX="目标路径前缀，例如 haitou"
```

### Personal Access Token 权限要求

为了正常使用迁移功能，需要在源和目标 GitLab 实例上创建具有足够权限的 Personal Access Token：

**源 GitLab Token 权限：**

- `read_api` - 读取项目和组信息

**目标 GitLab Token 权限：**

- `api` - 创建项目和组
- `write_repository` - 写入仓库内容

### 运行程序

```bash
go run main.go
```

### 配置选项

可以通过修改 [main.go](file:///home/mahuihuang/go/src/github.com/mahuihuang/migrate-gitlab/main.go) 中的配置来指定迁移范围：

- [SourceGroupPath](file:///home/mahuihuang/go/src/github.com/mahuihuang/migrate-gitlab/main.go#L18-L18) - 要迁移的源组路径，如果为空则迁移所有可访问的项目

## 工作原理

1. 初始化源和目标 GitLab 客户端
2. 获取需要迁移的项目列表
3. 对于每个项目：
   - 确保目标命名空间存在（自动创建）
   - 检查项目是否已存在，避免重复迁移
   - 构建包含认证信息的导入 URL
   - 在目标实例上创建项目并开始导入
   - 轮询等待导入完成
   - 迁移 Webhooks（Secret Token 除外）

## 注意事项

- 项目迁移过程中会自动处理命名空间的创建
- Webhook 的 Secret Token 无法通过 API 获取，因此需要在迁移后手动重新设置
- 已归档的项目不会被迁移
- 如果目标位置已存在同名项目，将跳过该迁移

## 依赖

- [go-gitlab](https://github.com/xanzy/go-gitlab) - GitLab API 客户端

## 许可证

[MIT License](LICENSE)

```

这个 README.md 文件提供了关于 GitLab 项目迁移工具的完整说明，包括功能特性、使用方法、配置选项、工作原理和注意事项等内容，可以帮助用户快速了解和使用这个工具。
```
