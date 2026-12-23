package orgdomain

// OwnsAccount reports whether login owns an account: it is the user, or an
// active owner of the organisation. An App's bot owns none.
func (d *Domain) OwnsAccount(login, account string) bool {
	if o := d.orgs[fold(account)]; o != nil {
		return o.isOwner(login)
	}
	return d.users[fold(account)] != nil && fold(login) == fold(account)
}
