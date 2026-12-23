package calendar

// Data for NSE equity and equity derivatives (CM, F&O); BSE follows the same
// list. Source: https://www.nseindia.com/resources/exchange-communication-holidays
// Dates are IST, formatted as time.DateOnly ("2006-01-02").

// years whose full holiday list is below. A year not listed has no sessions
// (fail closed): add next year's list when NSE publishes it in December.
var years = []int{2021, 2022, 2023, 2024, 2025, 2026, 2027}

// holidays are weekday closures, date → occasion. Weekends are closed anyway.
var holidays = map[string]string{
	// 2021: circular NSE/CMTR/46623 (11 Dec 2020).
	"2021-01-26": "Republic Day",
	"2021-03-11": "Mahashivratri",
	"2021-03-29": "Holi",
	"2021-04-02": "Good Friday",
	"2021-04-14": "Dr. Baba Saheb Ambedkar Jayanti",
	"2021-04-21": "Ram Navami",
	"2021-05-13": "Id-Ul-Fitr",
	"2021-07-21": "Bakri Id",
	"2021-08-19": "Muharram",
	"2021-09-10": "Ganesh Chaturthi",
	"2021-10-15": "Dussehra",
	"2021-11-05": "Diwali Balipratipada",
	"2021-11-19": "Gurunanak Jayanti",

	// 2022: circular NSE/CMTR/50560 (10 Dec 2021).
	"2022-01-26": "Republic Day",
	"2022-03-01": "Mahashivratri",
	"2022-03-18": "Holi",
	"2022-04-14": "Dr. Baba Saheb Ambedkar Jayanti, Mahavir Jayanti",
	"2022-04-15": "Good Friday",
	"2022-05-03": "Id-Ul-Fitr",
	"2022-08-09": "Muharram",
	"2022-08-15": "Independence Day",
	"2022-08-31": "Ganesh Chaturthi",
	"2022-10-05": "Dussehra",
	"2022-10-26": "Diwali Balipratipada",
	"2022-11-08": "Gurunanak Jayanti",

	// 2023: circular NSE/CMTR/54757 (8 Dec 2022), Bakri Id moved from 28 to 29
	// June by NSE/CMTR/57285.
	"2023-01-26": "Republic Day",
	"2023-03-07": "Holi",
	"2023-03-30": "Ram Navami",
	"2023-04-04": "Mahavir Jayanti",
	"2023-04-07": "Good Friday",
	"2023-04-14": "Dr. Baba Saheb Ambedkar Jayanti",
	"2023-05-01": "Maharashtra Day",
	"2023-06-29": "Bakri Id",
	"2023-08-15": "Independence Day",
	"2023-09-19": "Ganesh Chaturthi",
	"2023-10-02": "Mahatma Gandhi Jayanti",
	"2023-10-24": "Dussehra",
	"2023-11-14": "Diwali Balipratipada",
	"2023-11-27": "Gurunanak Jayanti",
	"2023-12-25": "Christmas",

	// 2024: circular NSE/CMTR/59722 (12 Dec 2023), 22 Jan added on 19 Jan, 20 May
	// by NSE/CMTR/61518 and 20 Nov by NSE/CMTR/64960.
	"2024-01-22": "Ram temple consecration",
	"2024-01-26": "Republic Day",
	"2024-03-08": "Mahashivratri",
	"2024-03-25": "Holi",
	"2024-03-29": "Good Friday",
	"2024-04-11": "Id-Ul-Fitr",
	"2024-04-17": "Shri Ram Navami",
	"2024-05-01": "Maharashtra Day",
	"2024-05-20": "Parliamentary elections, Mumbai",
	"2024-06-17": "Bakri Id",
	"2024-07-17": "Muharram",
	"2024-08-15": "Independence Day",
	"2024-10-02": "Mahatma Gandhi Jayanti",
	"2024-11-15": "Gurunanak Jayanti",
	"2024-11-20": "Assembly elections, Maharashtra",
	"2024-12-25": "Christmas",

	// 2025: circular NSE/CMTR/65587 (13 Dec 2024).
	"2025-02-26": "Mahashivratri",
	"2025-03-14": "Holi",
	"2025-03-31": "Id-Ul-Fitr",
	"2025-04-10": "Shri Mahavir Jayanti",
	"2025-04-14": "Dr. Baba Saheb Ambedkar Jayanti",
	"2025-04-18": "Good Friday",
	"2025-05-01": "Maharashtra Day",
	"2025-08-15": "Independence Day",
	"2025-08-27": "Ganesh Chaturthi",
	"2025-10-02": "Mahatma Gandhi Jayanti, Dussehra",
	"2025-10-22": "Diwali Balipratipada",
	"2025-11-05": "Prakash Gurpurb Sri Guru Nanak Dev",
	"2025-12-25": "Christmas",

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

	// 2027: circular NSE/FAOP/78112 (22 Dec 2026).
	"2027-01-26": "Republic Day",
	"2027-03-10": "Id-Ul-Fitr",
	"2027-03-22": "Holi",
	"2027-03-26": "Good Friday",
	"2027-04-14": "Dr. Baba Saheb Ambedkar Jayanti",
	"2027-04-15": "Shri Ram Navami",
	"2027-04-19": "Shri Mahavir Jayanti",
	"2027-05-17": "Bakri Id",
	"2027-06-16": "Muharram",
	"2027-10-29": "Diwali Laxmi Pujan", // Muhurat trading: add it to specials once NSE gives the times
}

// specials are sessions on days that are otherwise closed or have other
// hours. They override weekends and holidays.
var specials = map[string]special{
	// An outage halted NSE from about 11:40; it traded again from 15:45.
	"2021-02-24": {name: "Extended after an outage", hours: hours{
		preOpen: clock{9, 0}, open: clock{9, 15}, close: clock{17, 0},
	}},
	"2021-11-04": {name: "Muhurat trading", hours: hours{
		preOpen: clock{18, 0}, open: clock{18, 15}, close: clock{19, 15},
	}},
	"2022-10-24": {name: "Muhurat trading", hours: hours{
		preOpen: clock{18, 0}, open: clock{18, 15}, close: clock{19, 15},
	}},
	"2023-11-12": {name: "Muhurat trading", hours: hours{
		preOpen: clock{18, 0}, open: clock{18, 15}, close: clock{19, 15},
	}},
	"2024-01-20": {name: "Saturday session", hours: normal},
	// Two Saturdays that tested the disaster recovery site, closed from 10:00 to 11:30.
	"2024-03-02": {name: "Disaster recovery test", hours: hours{
		preOpen: clock{9, 0}, open: clock{9, 15}, close: clock{12, 30},
	}},
	"2024-05-18": {name: "Disaster recovery test", hours: hours{
		preOpen: clock{9, 0}, open: clock{9, 15}, close: clock{12, 30},
	}},
	"2024-11-01": {name: "Muhurat trading", hours: hours{
		preOpen: clock{17, 45}, open: clock{18, 0}, close: clock{19, 0},
	}},
	"2025-02-01": {name: "Union Budget", hours: normal},
	"2025-10-21": {name: "Muhurat trading", hours: hours{
		preOpen: clock{13, 30}, open: clock{13, 45}, close: clock{14, 45},
	}},
	"2026-02-01": {name: "Union Budget", hours: normal},
	"2026-11-08": {name: "Muhurat trading", hours: hours{
		preOpen: clock{14, 5}, open: clock{14, 20}, close: clock{15, 30},
	}},
}
