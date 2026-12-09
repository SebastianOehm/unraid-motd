package datasources

import (
	"strings"

	"github.com/shirou/gopsutil/v3/net"
)

type ConfNet struct {
	ConfBase `yaml:",inline"`
	IPv4     bool `yaml:"show_ipv4"`
	IPv6     bool `yaml:"show_ipv6"`
}

// Init is mandatory
func (c *ConfNet) Init() {
	// Base init must be called
	c.ConfBase.Init()

	c.IPv4 = true
	c.IPv6 = false
}

func GetNetworks(channel chan<- SourceReturn, conf *Conf) {
	sourceConf := conf.Networks
	sourceConf.Load(conf)

	returnData := NewSourceReturn(conf.debug)
	defer func() {
		channel <- returnData.Return()
	}()
	returnData.Content, returnData.Error = getNetworkInterfaces(&sourceConf)
}

// hiddenInterface reports whether an interface is left out: loopback, Docker
// bridges (br-*, docker0), container veth pairs and the VM bridge vnet0
func hiddenInterface(name string) bool {
	switch name {
	case "lo", "docker0", "vnet0":
		return true
	}

	return strings.HasPrefix(name, "br-") || strings.HasPrefix(name, "veth")
}

func getNetworkInterfaces(sourceConf *ConfNet) (content string, err error) {
	outputTable := GetTableWriter(sourceConf)

	nets, err := net.Interfaces()
	if err != nil {
		return unavailable(sourceConf, "Networks", "networks", err)
	}

	for _, net := range nets {
		if hiddenInterface(net.Name) {
			continue
		}

		if len(net.Addrs) == 0 {
			continue
		}

		addrs := ""

		for _, addr := range net.Addrs {
			if (strings.Contains(addr.Addr, ".") && sourceConf.IPv4) || (strings.Contains(addr.Addr, ":") && sourceConf.IPv6) {
				addrs += addr.Addr + "\n"
			}
		}

		if addrs != "" {
			outputTable.AppendRow([]interface{}{net.Name, strings.Trim(addrs, "\n")})
		}
	}

	content = RenderTable(outputTable, "Networks")

	return
}
