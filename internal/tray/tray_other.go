//go:build !windows

package tray

type Controller struct{}

func New(runtimeDir string, initialTooltip string, cb Callbacks) *Controller { return &Controller{} }
func (c *Controller) UpdateState(status Status, enabled bool, selectedNode string, tooltip string) {
}
func (c *Controller) Close() {}
