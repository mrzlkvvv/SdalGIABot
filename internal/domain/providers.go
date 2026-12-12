package domain

const Nimro = "nimro"
const RegionNovosibirsk = 54

// ProviderFor selects the highest-priority supported source at registration.
// Persist the selected ID on subscriptions and jobs so workers use the same source.
func ProviderFor(region int16, program Program) (string, bool) {
	if region == RegionNovosibirsk && (program == Grade9 || program == Grade11) {
		return Nimro, true
	}
	return "", false
}
