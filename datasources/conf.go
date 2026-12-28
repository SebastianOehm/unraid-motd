package datasources

// Conf is the combined config struct, defines YAML file
type Conf struct {
	ConfGlobal    `yaml:"global"`
	Header        ConfHeader        `yaml:"header"`
	CPU           ConfTempCPU       `yaml:"cpu"`
	Docker        ConfDocker        `yaml:"docker"`
	Compose       ConfCompose       `yaml:"compose"`
	VMs           ConfVMs           `yaml:"vms"`
	UPS           ConfUPS           `yaml:"ups"`
	GPU           ConfGPU           `yaml:"gpu"`
	ZFS           ConfZFS           `yaml:"zfs"`
	Disks         ConfDisks         `yaml:"disks"`
	Updates       ConfUpdates       `yaml:"updates"`
	Notifications ConfNotifications `yaml:"notifications"`
	SSH           ConfSSH           `yaml:"ssh"`
	SysInfo       ConfSysInfo       `yaml:"sysinfo"`
	UserDrives    ConfDrives        `yaml:"user-drives"`
	SystemDrives  ConfDrives        `yaml:"system-drives"`
	Networks      ConfNet           `yaml:"network"`
	Services      ConfServices      `yaml:"services"`
}

// Init a config with sane default values
func (c *Conf) Init() {
	// Set global defaults
	c.WarnOnly = true
	c.Border = true
	c.ColPad = 1
	c.ColDef = [][]string{
		{"sysinfo"},
		{"docker", "cpu"},
		{"services", "networks"},
		{"user-drives", "system-drives"},
	}
	c.FixedTableWidth = 60
	c.Timeout = 10
	c.Header.Init()
	// Init data source configs
	c.CPU.Init()
	c.Docker.Init()
	c.Compose.Init()
	c.VMs.Init()
	c.UPS.Init()
	c.GPU.Init()
	c.ZFS.Init()
	c.Disks.Init()
	c.Updates.Init()
	c.Notifications.Init()
	c.SSH.Init()
	c.SysInfo.Init()
	c.UserDrives.Init()
	c.SystemDrives.Init()
	c.Networks.Init()
	c.Services.Init()
}
