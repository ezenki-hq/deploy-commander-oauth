package httpserver

import (
	"errors"
	"fmt"
	"net"
	"strconv"
)

type Ports struct{ Manager, Extension, Callback int }

func DefaultPorts() Ports { return Ports{Manager: 8080, Extension: 8082, Callback: 8081} }
func (p Ports) Validate() error {
	values := map[int]string{}
	for name, value := range map[string]int{"manager": p.Manager, "extension": p.Extension, "callback": p.Callback} {
		if value < 1 || value > 65535 {
			return fmt.Errorf("%s port must be 1..65535", name)
		}
		if previous, ok := values[value]; ok {
			return fmt.Errorf("%s and %s ports must be distinct", previous, name)
		}
		values[value] = name
	}
	return nil
}
func PortAddress(port int) string { return net.JoinHostPort("0.0.0.0", strconv.Itoa(port)) }

var ErrNotReady = errors.New("not ready")
