package sendlimit

import (
	"testing"
	"time"
)

func TestLegacyAndExplicitLimits(t *testing.T) {
	const base = `{"window":"1h","max_per_email":3,"max_per_ip":7`
	got, err := Email([]byte(base + "}"))
	if err != nil || got != (Policy{time.Hour, time.Minute, 3, 7, 10, 200, 30, 2000}) {
		t.Fatal(got, err)
	}
	large, err := Email([]byte(`{"window":"24h","max_per_email":20,"max_per_ip":250}`))
	if err != nil || large.Target != 20 || large.IP != 250 || large.IPDay != 200 || large.TargetDay != 10 {
		t.Fatal(large, err)
	}
	sms, err := SMS([]byte(SMSDefault))
	if err != nil || sms != (Policy{15 * time.Minute, time.Minute, 5, 20, 10, 200, 20, 1000}) {
		t.Fatal(sms, err)
	}
	legacySMS, err := SMS([]byte(`{"window":"15m","max_per_phone":5,"max_per_ip":20}`))
	if err != nil || legacySMS != sms {
		t.Fatal(legacySMS, err)
	}
	oldMail, err := Email([]byte(base + `,"max_per_ip_day":50,"max_per_day":500}`))
	if err != nil || oldMail.IPDay != 50 || oldMail.Day != 500 {
		t.Fatal(oldMail, err)
	}
	oldSMS, err := SMS([]byte(`{"window":"15m","max_per_phone":5,"max_per_ip":20,"max_per_ip_day":50,"max_per_day":300}`))
	if err != nil || oldSMS.IPDay != 50 || oldSMS.Day != 300 {
		t.Fatal(oldSMS, err)
	}
	for _, x := range []string{`"cooldown":null`, `"cooldown":"0s"`, `"max_per_day":0`, `"max_per_ip_day":null`, `"max_per_target_day":-1`, `"max_per_minute":1.5`, `"unknown":1`} {
		if _, err := Email([]byte(base + "," + x + "}")); err == nil {
			t.Errorf("accepted %s", x)
		}
	}
}
