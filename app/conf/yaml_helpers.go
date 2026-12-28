package conf

import (
	"errors"
	"strings"

	"gopkg.in/yaml.v3"
)

// ErrAdminConfigUnavailable 在无活动配置文件（如 serverless）时返回。
var ErrAdminConfigUnavailable = errors.New("admin config file is unavailable")

func setStringChild(root *yaml.Node, key string, value string) {
	setMappingChild(root, key, &yaml.Node{Kind: yaml.ScalarNode, Value: strings.TrimSpace(value)})
}
