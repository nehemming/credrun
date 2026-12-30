package onepassword

import "time"

// SetTimeout changes how long the provider waits.
func (p *Provider) SetTimeout(limit time.Duration) { p.timeout = limit }
