package orgdomain

// TeamID is the ID of the organisation's team with the slug, if there is one.
func (d *Domain) TeamID(orgLogin, slug string) (int64, bool) {
	t := d.teams[teamKey(orgLogin, slug)]
	if t == nil {
		return 0, false
	}
	return t.id, true
}
