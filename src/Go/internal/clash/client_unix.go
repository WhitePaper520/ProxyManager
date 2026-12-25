//go:build !windows

package clash

import (
	"context"
	"errors"
	"proxymanager/internal/core"
)

type unixClient struct{ cfg core.Config }

// NewController returns a placeholder controller on non-Windows platforms.
func NewController(cfg core.Config) Controller { return &unixClient{cfg: cfg} }

var errUnsupported = errors.New("当前平台暂未实现 Clash 控制通道")

func (c *unixClient) MainPID() (int, error)                          { return 0, errUnsupported }
func (c *unixClient) Inspect() Environment                               { return Environment{} }
func (c *unixClient) Status() Status                                 { return Status{Online: false} }
func (c *unixClient) ActiveGroups(context.Context) (map[string]string, error) { return nil, errUnsupported }
func (c *unixClient) SelectGroup(context.Context, string, string) error       { return errUnsupported }
func (c *unixClient) Reload(context.Context, string) error                    { return errUnsupported }
func (c *unixClient) Delay(context.Context, string, string) (int, error)      { return 0, errUnsupported }
func (c *unixClient) CorePath() string                                        { return "" }
func (c *unixClient) Connections(context.Context) ([]ConnectionInfo, error) { return nil, errUnsupported }
func (c *unixClient) CloseConnection(context.Context, string) error             { return errUnsupported }
