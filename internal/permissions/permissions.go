package permissions

const (
	ProductsManage      = "products.manage"
	OrdersManage        = "orders.manage"
	CustomersView       = "customers.view"
	SettingsManage      = "settings.manage"
	StaffManage         = "staff.manage"
	ReviewsManage       = "reviews.manage"
	AnalyticsView       = "analytics.view"
	BillingManage       = "billing.manage"
	RBACManage          = "rbac.manage"
	DisputesManage      = "disputes.manage"
	VerificationsManage = "verifications.manage"
	CarouselManage      = "carousel.manage"
	NotificationsView   = "notifications.view"
	BankManage          = "bank.manage"
)

// Must match the seeded role slug exactly — the RBAC superuser bypass and the
// /admin gate compare it against user.RoleSlug ("PLATFORM_ADMIN").
const RolePlatformAdmin = "PLATFORM_ADMIN"
