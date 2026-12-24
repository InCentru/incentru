// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"regexp"
	"time"
)

// wordPressReleased are the days WordPress's versions came out, from
// https://wordpress.org/download/releases/, read on 24 December 2026.
var wordPressReleased = map[string]string{
	"3.9": "2014-04-16", "4.0": "2014-09-04", "4.1": "2014-12-18", "4.2": "2015-04-23", "4.3": "2015-08-18",
	"4.4": "2015-12-08", "4.5": "2016-04-12", "4.6": "2016-08-16", "4.7": "2016-12-06", "4.8": "2017-06-08",
	"4.9": "2017-11-16", "5.0": "2018-12-06", "5.1": "2019-02-21", "5.2": "2019-05-07", "5.3": "2019-11-12",
	"5.4": "2020-03-31", "5.5": "2020-08-11", "5.6": "2020-12-08", "5.7": "2021-03-09", "5.8": "2021-07-20",
	"5.9": "2022-01-25", "6.0": "2022-05-24", "6.1": "2022-11-02", "6.2": "2023-03-29", "6.3": "2023-08-08",
	"6.4": "2023-11-07", "6.5": "2024-04-02", "6.6": "2024-07-16", "6.7": "2024-11-12", "6.8": "2025-04-15",
	"6.9": "2025-12-02", "7.0": "2026-05-20", "7.1": "2026-08-19", "7.2": "2026-12-08",
}

// phpEnded are the days PHP's versions get their last security repairs, from
// https://www.php.net/supported-versions.php and https://www.php.net/eol.php, read on
// 24 December 2026.
var phpEnded = map[string]string{
	"5.2": "2011-01-06", "5.3": "2014-08-14", "5.4": "2015-09-03", "5.5": "2016-07-21", "5.6": "2018-12-31",
	"7.0": "2019-01-10", "7.1": "2019-12-01", "7.2": "2020-11-30", "7.3": "2021-12-06", "7.4": "2022-11-28",
	"8.0": "2023-11-26", "8.1": "2025-12-31", "8.2": "2026-12-31", "8.3": "2027-12-31", "8.4": "2028-12-31",
	"8.5": "2029-12-31", "8.6": "2030-12-31",
}

var (
	wordPressVersion = regexp.MustCompile(`^WordPress ((\d+\.\d+)[\w.-]*)`)
	phpVersion       = regexp.MustCompile(`\bPHP/((\d+\.\d+)[\w.-]*)`)
)

// oldWordPress reads a page's generator: the version, when its line came out, and whether that is
// more than 18 months ago. A version that is not in the table is not known to be old.
func oldWordPress(generator string, now time.Time) (version string, released time.Time, old bool) {
	m := wordPressVersion.FindStringSubmatch(generator)
	if m == nil {
		return "", time.Time{}, false
	}
	t, err := time.Parse(time.DateOnly, wordPressReleased[m[2]])
	return m[1], t, err == nil && t.AddDate(0, 18, 0).Before(now)
}

// oldPHP reads an X-Powered-By header: the version, the day of its last security repairs, and
// whether that day is over.
func oldPHP(poweredBy string, now time.Time) (version string, ended time.Time, old bool) {
	m := phpVersion.FindStringSubmatch(poweredBy)
	if m == nil {
		return "", time.Time{}, false
	}
	t, err := time.Parse(time.DateOnly, phpEnded[m[2]])
	return m[1], t, err == nil && t.AddDate(0, 0, 1).Before(now)
}
