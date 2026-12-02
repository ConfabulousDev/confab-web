package admin

// IsSuperAdminForTest exposes isSuperAdmin to the external admin_test package.
// Production code outside admin must use IsEffectiveAdmin (the admin union).
var IsSuperAdminForTest = isSuperAdmin
