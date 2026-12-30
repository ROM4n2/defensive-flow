//go:build !windows

package proc

import "context"

func (osPTYStarter) StartPTY(context.Context, PTYSpec) (PTYProcess, error) {
	return nil, ErrPTYUnsupported
}
