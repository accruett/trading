package calendar

// Data for NSE equity and equity derivatives (CM, F&O); BSE follows the same
// list. Source: https://www.nseindia.com/resources/exchange-communication-holidays
// Dates are IST, formatted as time.DateOnly ("2006-01-02").

// years whose full holiday list is below. A year not listed has no sessions
// (fail closed): add next year's list when NSE publishes it in December.
var years = []int{2026}

// holidays are weekday closures, date → occasion. Weekends are closed anyway.
var holidays = map[string]string{
	// 2026: circular NSE/CMTR/71775 (12 Dec 2025), 15 Jan added by NSE/CMTR/72260.
	"2026-01-15": "Municipal corporation elections, Maharashtra",
	"2026-01-26": "Republic Day",
	"2026-03-03": "Holi",
	"2026-03-26": "Shri Ram Navami",
	"2026-03-31": "Shri Mahavir Jayanti",
	"2026-04-03": "Good Friday",
	"2026-04-14": "Dr. Baba Saheb Ambedkar Jayanti",
	"2026-05-01": "Maharashtra Day",
	"2026-05-28": "Bakri Id",
	"2026-06-26": "Muharram",
	"2026-09-14": "Ganesh Chaturthi",
	"2026-10-02": "Mahatma Gandhi Jayanti",
	"2026-10-20": "Dussehra",
	"2026-11-10": "Diwali Balipratipada",
	"2026-11-24": "Prakash Gurpurb Sri Guru Nanak Dev",
	"2026-12-25": "Christmas",
}

// specials are sessions on days that are otherwise closed or have other
// hours. They override weekends and holidays.
var specials = map[string]special{
	"2026-02-01": {name: "Union Budget", hours: normal},
	"2026-11-08": {name: "Muhurat trading", hours: hours{
		preOpen: clock{14, 5}, preOpenMatch: clock{14, 13}, open: clock{14, 20}, close: clock{15, 30},
	}},
}
