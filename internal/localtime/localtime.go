// Package localtime is the time zone of the people who use the site. The
// database and the logs stay in UTC; pages show this zone, and a "day" in a
// filter or a chart is a day of this zone.
package localtime

import (
	"time"
	_ "time/tzdata" // the runtime image is not relied on to have the zones
)

// Name is the zone by its name in the tz database, which PostgreSQL knows too.
const Name = "Europe/Kyiv"

// Zone is the zone itself, with its summer time.
var Zone = load()

func load() *time.Location {
	l, err := time.LoadLocation(Name)
	if err != nil {
		panic("localtime: " + err.Error()) // the zones are compiled in
	}
	return l
}
