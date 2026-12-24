package webhook

// ownPackage is the package event, which GitHub recommends in place of
// registry_package and sends to no App, only to repositories' and organisations'
// own webhooks (documented: orgdomain.WebhookEvent's OwnOnly). Its descriptions are
// registry_package's to the letter, so it has the same causes and withholds the
// same (docs/packages.md#webhooks).
func ownPackage() Family { return Family{Event: "package", Causes: packageCauses()} }
