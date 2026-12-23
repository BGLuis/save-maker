// Package ticks escreve e lê datas e durações contadas em ticks de 100 ns desde
// 1/1/0001, como fazem o .NET e a Unreal Engine.
package ticks

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"time"
)

const (
	perSecond  = 10_000_000
	perDay     = 86_400 * perSecond
	unix       = 621_355_968_000_000_000
	maxDate    = 3_155_378_975_999_999_999
	dateLayout = "2006-01-02T15:04:05.9999999"
)

var spanText = regexp.MustCompile(`^(-)?(?:([0-9]{1,8})\.)?([0-9]{1,2}):([0-9]{1,2}):([0-9]{1,2})(?:\.([0-9]{1,7}))?$`)

// ShowDate devolve false se n não é uma data entre os anos 1 e 9999.
func ShowDate(n int64) (string, bool) {
	if n < 0 || n > maxDate {
		return "", false
	}
	n -= unix
	sec := n / perSecond
	return time.Unix(sec, (n-sec*perSecond)*100).UTC().Format(dateLayout), true
}

// ParseDate lê o que ShowDate escreve.
func ParseDate(text string) (int64, error) {
	t, err := time.Parse(dateLayout, text)
	if err != nil || t.Year() < 1 {
		return 0, fmt.Errorf("%q não é uma data como 2024-12-31T23:59:59", text)
	}
	return t.Unix()*perSecond + int64(t.Nanosecond()/100) + unix, nil
}

// ShowSpan escreve a duração como o .NET: [-][d.]hh:mm:ss[.fffffff].
func ShowSpan(ticks int64) string {
	n, out := uint64(ticks), ""
	if ticks < 0 {
		n, out = -n, "-"
	}
	if days := n / perDay; days > 0 {
		out += fmt.Sprintf("%d.", days)
	}
	sec := n % perDay / perSecond
	out += fmt.Sprintf("%02d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	if frac := n % perSecond; frac > 0 {
		out += fmt.Sprintf(".%07d", frac)
	}
	return out
}

// ParseSpan lê o que ShowSpan escreve.
func ParseSpan(text string) (int64, error) {
	bad := fmt.Errorf("%q não é uma duração como 1.23:59:59 (dias.horas:minutos:segundos)", text)
	m := spanText.FindStringSubmatch(text)
	if m == nil {
		return 0, bad
	}
	var part [4]uint64
	for i := range part {
		part[i], _ = strconv.ParseUint("0"+m[i+2], 10, 64)
	}
	frac, _ := strconv.ParseUint((m[6] + "0000000")[:7], 10, 64)
	if part[0] > math.MaxInt64/perDay || part[1] > 23 || part[2] > 59 || part[3] > 59 {
		return 0, bad
	}
	n := part[0]*perDay + (part[1]*3600+part[2]*60+part[3])*perSecond + frac
	if m[1] != "" && n <= 1<<63 {
		return int64(-n), nil
	}
	if n > math.MaxInt64 {
		return 0, bad
	}
	return int64(n), nil
}
