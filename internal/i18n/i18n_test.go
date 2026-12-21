package i18n

import "testing"

func TestNormalizeAndAcceptLanguage(t *testing.T) {
	cases := map[string]Lang{"zh": ZH, "zh-CN": ZH, "ZH-hant": ZH, "en": EN, "en-US": EN, "EN ": EN, "fr": "", "": ""}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
	if l := FromAcceptLanguage("en-US,en;q=0.9,zh-CN;q=0.8"); l != EN {
		t.Errorf("Accept-Language en first = %q", l)
	}
	if l := FromAcceptLanguage("zh-CN,zh;q=0.9,en;q=0.8"); l != ZH {
		t.Errorf("Accept-Language zh first = %q", l)
	}
	if l := FromAcceptLanguage("fr-FR,en;q=0.5"); l != EN {
		t.Errorf("fallback match = %q", l)
	}
	if l := FromAcceptLanguage("fr-FR"); l != ZH {
		t.Errorf("default should be zh, got %q", l)
	}
	if l := FromAcceptLanguage(""); l != ZH {
		t.Errorf("empty default should be zh, got %q", l)
	}
	if l := FromAcceptLanguage("zh;q=0.2,en;q=0.8"); l != EN {
		t.Errorf("quality ordering wrong: %q", l)
	}
}

func TestTranslator(t *testing.T) {
	zh := New(ZH)
	en := New(EN)
	fallback := New(Lang("xx"))
	if zh.T("中文", "English") != "中文" || en.T("中文", "English") != "English" {
		t.Error("T selection wrong")
	}
	if en.T("只有中文", "") != "只有中文" {
		t.Error("empty English should fall back to Chinese")
	}
	if fallback.Lang != EN {
		t.Errorf("unknown language should fall back to English, got %q", fallback.Lang)
	}
	if en.Tf("%d 项", "%d items", 5) != "5 items" || zh.Tf("%d 项", "%d items", 5) != "5 项" {
		t.Error("Tf formatting wrong")
	}
}
