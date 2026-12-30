package vault

// DisableGrace 让消失的文件立即视为删除，仅供其他包的测试使用。
func (v *Vault) DisableGrace() { v.grace = 0 }
