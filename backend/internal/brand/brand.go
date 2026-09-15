// Package brand holds the product's name, in one place.
//
// Everything that prints the brand — the bot's help, the consultant's
// prompt, the take-back programme's rules, a push's sender — reads it from
// here, so a rename is a one-line change and never a grep. The tenant code
// is here too: it is the brand as the database spells it, and every shop
// code hangs off it as «<tenant>:<shop>».
package brand

const (
	// Name is the product's name as people see it.
	Name = "Lumi"

	// Refresh is the empty-container take-back programme.
	Refresh = Name + " Refresh"

	// Tenant is the code of the one tenant the demo world is written into.
	Tenant = "lumi"

	// Online is the web shop's code within the tenant; OnlineSource is the
	// full source code the chat routes to by default.
	Online       = "online"
	OnlineSource = Tenant + ":" + Online
)
