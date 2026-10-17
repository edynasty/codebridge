//go:build darwin && p27qualification

package hostipc

// The acceptance method is absent from normal products and their frozen table.
func init() {
	methodIndex["p27.qualify"] = MethodSpec{Name: "p27.qualify", Direction: AppToDaemon, Roles: []Role{RoleApp}, Implemented: true}
}
