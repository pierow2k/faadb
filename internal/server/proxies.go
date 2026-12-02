package server

import (
	"errors"
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
)

// errWildcardProxy reports use of the unsupported "*" option.
var errWildcardProxy = errors.New("wildcard proxy is unsupported; use none or list the proxy IP addresses or CIDRs")

// SetTrustedProxies configures engine to accept forwarded client IPs from a
// comma-separated list of IP addresses or CIDR ranges. An empty option or
// "none" disables forwarding. Call it before serving requests. It returns
// an error for a wildcard or invalid address.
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
