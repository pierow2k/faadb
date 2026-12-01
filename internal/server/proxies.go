package server

import (
	"errors"
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
)

var errWildcardProxy = errors.New("wildcard proxy is unsupported; use none or list the proxy IP addresses or CIDRs")

// SetTrustedProxies configures which proxy IPs or CIDRs may forward a client IP.
// An empty value or "none" disables forwarded client IPs.
func SetTrustedProxies(engine *gin.Engine, option string) error {
	option = strings.TrimSpace(option)

	var proxies []string
	if option != "" && option != "none" {
		proxies = strings.Split(option, ",")
		for index, proxy := range proxies {
			proxies[index] = strings.TrimSpace(proxy)
			if proxies[index] == "*" {
				return errWildcardProxy
			}
		}
	}

	if err := engine.SetTrustedProxies(proxies); err != nil {
		return fmt.Errorf("configure trusted proxy IPs or CIDRs: %w", err)
	}

	return nil
}
