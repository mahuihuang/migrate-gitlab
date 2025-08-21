package main

import (
	"fmt"
	"log"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"github.com/xanzy/go-gitlab"
)

// Config 存储了迁移所需的配置信息
type Config struct {
	SourceGitlabURL string // 源 GitLab 地址, 例如 "https://gitlab.com"
	SourceToken     string // 源 GitLab 的 Personal Access Token
	SourceGroupPath string // 要迁移的源 Group 路径，如果为空，则迁移所有项目

	TargetGitlabURL string // 目标 GitLab 地址
	TargetToken     string // 目标 GitLab 的 Personal Access Token
	TargetPrefix    string // 目标路径的前缀, 例如 "haitou"
}

func main() {
	// --- 配置 ---
	// 请在这里填入你的配置信息
	// 建议使用环境变量或配置文件来管理敏感信息
	cfg := &Config{
		SourceGitlabURL: os.Getenv("SOURCE_GITLAB_URL"),
		SourceToken:     os.Getenv("SOURCE_GITLAB_TOKEN"), // 推荐从环境变量读取
		SourceGroupPath: "",                               // 要迁移的组, 如果为空字符串""则迁移该用户能访问的所有项目

		TargetGitlabURL: os.Getenv("TARGET_GITLAB_URL"),
		TargetToken:     os.Getenv("TARGET_GITLAB_TOKEN"), // 推荐从环境变量读取
		TargetPrefix:    os.Getenv("TARGET_PREFIX"),       // 目标路径的前缀, 例如 "haitou"
	}

	// 验证配置
	if cfg.SourceToken == "" || cfg.TargetToken == "" || cfg.TargetGitlabURL == "" || cfg.SourceGitlabURL == "" {
		log.Fatal("错误: 请设置 SOURCE_GITLAB_TOKEN, TARGET_GITLAB_TOKEN, SOURCE_GITLAB_URL, TARGET_GITLAB_TOKEN环境变量")
	}

	// 初始化 GitLab 客户端
	sourceClient, err := gitlab.NewClient(cfg.SourceToken, gitlab.WithBaseURL(cfg.SourceGitlabURL))
	if err != nil {
		log.Fatalf("无法创建源 GitLab 客户端: %v", err)
	}

	targetClient, err := gitlab.NewClient(cfg.TargetToken, gitlab.WithBaseURL(cfg.TargetGitlabURL))
	if err != nil {
		log.Fatalf("无法创建目标 GitLab 客户端: %v", err)
	}

	log.Println("GitLab 客户端初始化成功")

	// 获取所有需要迁移的项目
	projectsToMigrate, err := getProjectsToMigrate(sourceClient, cfg.SourceGroupPath)
	if err != nil {
		log.Fatalf("获取待迁移项目列表失败: %v", err)
	}

	log.Printf("发现 %d 个项目需要迁移", len(projectsToMigrate))

	// 遍历并迁移每个项目
	for _, project := range projectsToMigrate {
		log.Printf("--- 开始迁移项目: %s ---", project.PathWithNamespace)
		err := migrateProject(sourceClient, targetClient, project, cfg)
		if err != nil {
			log.Printf("迁移项目 %s 时发生错误: %v", project.PathWithNamespace, err)
		} else {
			log.Printf("--- 成功迁移项目: %s ---", project.PathWithNamespace)
		}
		fmt.Println() // 添加空行以分隔日志
	}
}

// getProjectsToMigrate 获取源 GitLab 中需要迁移的项目列表
func getProjectsToMigrate(client *gitlab.Client, groupPath string) ([]*gitlab.Project, error) {
	var allProjects []*gitlab.Project
	opt := &gitlab.ListProjectsOptions{
		ListOptions: gitlab.ListOptions{
			PerPage: 100,
		},
		Archived: gitlab.Bool(false), // 不迁移已归档的项目
	}

	if groupPath != "" {
		// 如果指定了 Group，则只获取该 Group 下的项目
		group, _, err := client.Groups.GetGroup(groupPath, &gitlab.GetGroupOptions{})
		if err != nil {
			return nil, fmt.Errorf("找不到源 Group '%s': %w", groupPath, err)
		}
		projects, _, err := client.Groups.ListGroupProjects(group.ID, &gitlab.ListGroupProjectsOptions{
			ListOptions:      opt.ListOptions,
			Archived:         opt.Archived,
			IncludeSubGroups: gitlab.Bool(false), // 根据需要设置该值
			WithShared:       gitlab.Bool(true),  // 根据需要设置该值
		})
		if err != nil {
			return nil, err
		}
		allProjects = append(allProjects, projects...)
	} else {
		// 如果未指定 Group，则获取该用户能访问的所有项目
		for {
			projects, resp, err := client.Projects.ListProjects(opt)
			if err != nil {
				return nil, err
			}
			allProjects = append(allProjects, projects...)
			if resp.NextPage == 0 {
				break
			}
			opt.Page = resp.NextPage
		}
	}

	return allProjects, nil
}

// migrateProject 执行单个项目的迁移
func migrateProject(sourceClient, targetClient *gitlab.Client, sourceProject *gitlab.Project, cfg *Config) error {
	// 1. 确定目标 Namespace 路径并确保其存在
	targetNamespacePath := path.Join(cfg.TargetPrefix, sourceProject.Namespace.Path)
	targetNamespace, err := ensureGroupExists(targetClient, targetNamespacePath)
	if err != nil {
		return fmt.Errorf("无法确保目标 Group '%s' 存在: %w", targetNamespacePath, err)
	}
	log.Printf("目标 Group '%s' (ID: %d) 已就绪", targetNamespace.FullPath, targetNamespace.ID)

	// 2. 检查目标项目是否已存在
	targetProjectPathWithNamespace := path.Join(targetNamespacePath, sourceProject.Path)
	_, resp, err := targetClient.Projects.GetProject(targetProjectPathWithNamespace, &gitlab.GetProjectOptions{})
	if err != nil && resp.StatusCode != 404 {
		return fmt.Errorf("检查目标项目是否存在时出错: %w", err)
	}
	if resp.StatusCode == 200 {
		log.Printf("项目 '%s' 在目标位置已存在，跳过导入", targetProjectPathWithNamespace)
		return nil
	}

	// 3. 构建导入 URL (包含 token)
	parsedURL, err := url.Parse(sourceProject.HTTPURLToRepo)
	if err != nil {
		return fmt.Errorf("解析源仓库 URL 失败: %w", err)
	}
	// 格式: https://oauth2:<token>@gitlab.example.com/group/project.git
	importURL := fmt.Sprintf("%s://oauth2:%s@%s%s", parsedURL.Scheme, cfg.SourceToken, parsedURL.Host, parsedURL.Path)

	// 4. 使用导入 URL 创建项目
	log.Printf("开始向 '%s' 导入项目 '%s'", targetNamespacePath, sourceProject.Name)
	p, _, err := targetClient.Projects.CreateProject(&gitlab.CreateProjectOptions{
		Name:        gitlab.String(sourceProject.Name),
		Path:        gitlab.String(sourceProject.Path),
		NamespaceID: gitlab.Int(targetNamespace.ID),
		Description: gitlab.String(sourceProject.Description),
		Visibility:  &sourceProject.Visibility,
		ImportURL:   gitlab.String(importURL),
	})
	if err != nil {
		return fmt.Errorf("通过 URL 导入项目失败: %w", err)
	}
	log.Printf("项目创建请求已发送, 新项目 ID: %d. 等待导入完成...", p.ID)

	// 5. 轮询导入状态
	targetProject, err := waitForImportToComplete(targetClient, p.ID)
	if err != nil {
		return err
	}
	log.Printf("项目 '%s' 导入成功", targetProject.PathWithNamespace)

	// 6. 迁移 Webhooks
	err = migrateWebhooks(sourceClient, targetClient, sourceProject.ID, targetProject.ID)
	if err != nil {
		// Webhook 迁移失败不应中断整个流程，只记录警告
		log.Printf("警告: 迁移项目 '%s' 的 Webhook 失败: %v", sourceProject.PathWithNamespace, err)
	}

	return nil
}

// ensureGroupExists 确保一个 Group (及其所有父 Group) 存在，如果不存在则创建
func ensureGroupExists(client *gitlab.Client, fullPath string) (*gitlab.Group, error) {
	group, resp, err := client.Groups.GetGroup(fullPath, &gitlab.GetGroupOptions{})
	if err == nil {
		return group, nil // Group 已存在
	}

	// 如果错误不是 404 Not Found，则返回错误
	if resp.StatusCode != 404 {
		return nil, fmt.Errorf("获取 Group '%s' 时出错: %w", fullPath, err)
	}

	// Group 不存在，需要创建
	log.Printf("Group '%s' 不存在, 尝试创建...", fullPath)
	parts := strings.Split(fullPath, "/")
	var parentID *int
	currentPath := ""

	for _, part := range parts {
		if currentPath == "" {
			currentPath = part
		} else {
			currentPath = currentPath + "/" + part
		}

		g, res, err := client.Groups.GetGroup(currentPath, &gitlab.GetGroupOptions{})
		if err != nil && res.StatusCode != 404 {
			return nil, fmt.Errorf("检查子 Group '%s' 状态时出错: %w", currentPath, err)
		}

		if res.StatusCode == 404 {
			// 创建这个层级的 Group
			log.Printf("正在创建 Group: %s", currentPath)
			createdGroup, _, err := client.Groups.CreateGroup(&gitlab.CreateGroupOptions{
				Name:     gitlab.String(part),
				Path:     gitlab.String(part),
				ParentID: parentID,
			})
			if err != nil {
				return nil, fmt.Errorf("创建 Group '%s' 失败: %w", currentPath, err)
			}
			parentID = gitlab.Int(createdGroup.ID)
			group = createdGroup
		} else {
			parentID = gitlab.Int(g.ID)
			group = g
		}
	}
	return group, nil
}

// waitForImportToComplete 等待项目导入完成
func waitForImportToComplete(client *gitlab.Client, projectID int) (*gitlab.Project, error) {
	for {
		p, _, err := client.Projects.GetProject(projectID, &gitlab.GetProjectOptions{})
		if err != nil {
			return nil, fmt.Errorf("轮询导入状态失败: %w", err)
		}

		switch p.ImportStatus {
		case "finished":
			return p, nil
		case "failed":
			// 可以添加更详细的错误信息获取
			return nil, fmt.Errorf("项目 %d 导入失败", projectID)
		default:
			log.Printf("项目 %d 正在导入中 (状态: %s), 10秒后重试...", projectID, p.ImportStatus)
			time.Sleep(10 * time.Second)
		}
	}
}

// migrateWebhooks 迁移项目的 Webhooks
func migrateWebhooks(sourceClient, targetClient *gitlab.Client, sourceProjectID, targetProjectID int) error {
	hooks, _, err := sourceClient.Projects.ListProjectHooks(sourceProjectID, nil)
	if err != nil {
		return fmt.Errorf("获取源项目 Webhook 失败: %w", err)
	}

	if len(hooks) == 0 {
		log.Println("源项目没有需要迁移的 Webhook")
		return nil
	}

	log.Printf("发现 %d 个 Webhook, 开始迁移...", len(hooks))
	for _, hook := range hooks {
		_, _, err := targetClient.Projects.AddProjectHook(targetProjectID, &gitlab.AddProjectHookOptions{
			URL:                   gitlab.String(hook.URL),
			PushEvents:            gitlab.Bool(hook.PushEvents),
			IssuesEvents:          gitlab.Bool(hook.IssuesEvents),
			MergeRequestsEvents:   gitlab.Bool(hook.MergeRequestsEvents),
			TagPushEvents:         gitlab.Bool(hook.TagPushEvents),
			NoteEvents:            gitlab.Bool(hook.NoteEvents),
			JobEvents:             gitlab.Bool(hook.JobEvents),
			PipelineEvents:        gitlab.Bool(hook.PipelineEvents),
			WikiPageEvents:        gitlab.Bool(hook.WikiPageEvents),
			EnableSSLVerification: gitlab.Bool(hook.EnableSSLVerification),
			// 注意: Secret Token 不会被暴露在 API 中，所以无法迁移。需要手动重新设置。
		})
		if err != nil {
			log.Printf("警告: 创建 Webhook '%s' 失败: %v", hook.URL, err)
		} else {
			log.Printf("成功迁移 Webhook: %s", hook.URL)
		}
	}
	return nil
}
