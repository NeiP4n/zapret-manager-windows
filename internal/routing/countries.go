package routing

import (
	"sort"
	"strings"
	"unicode"
)

// Country is where a VPN node lives, as far as its name can tell. Providers
// almost always write the country (or its flag) into node names; anything
// unrecognized honestly falls back to 🌐 «Неизвестно» — no geo-IP database.
type Country struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Flag string `json:"flag"`
}

var UnknownCountry = Country{Code: "", Name: "Неизвестно", Flag: "🌐"}

// flagOf builds the flag emoji for an ISO 3166-1 alpha-2 code.
func flagOf(code string) string {
	if len(code) != 2 {
		return "🌐"
	}
	r := []rune{0x1F1E6 + rune(code[0]-'A'), 0x1F1E6 + rune(code[1]-'A')}
	return string(r)
}

type countryDef struct {
	code    string
	name    string // Russian display name
	aliases string // comma-separated lowercase tokens/phrases
}

var countryDefs = []countryDef{
	{"RU", "Россия", "russia, россия, moscow, москва, spb, питер, петербург"},
	{"UA", "Украина", "ukraine, украина, kyiv, kiev, киев"},
	{"BY", "Беларусь", "belarus, беларусь, minsk, минск"},
	{"KZ", "Казахстан", "kazakhstan, казахстан, almaty, алматы"},
	{"AM", "Армения", "armenia, армения, yerevan, ереван"},
	{"GE", "Грузия", "georgia, грузия, tbilisi, тбилиси"},
	{"AZ", "Азербайджан", "azerbaijan, азербайджан, baku, баку"},
	{"MD", "Молдова", "moldova, молдова, chisinau"},
	{"UZ", "Узбекистан", "uzbekistan, узбекистан, tashkent"},
	{"KG", "Киргизия", "kyrgyzstan, киргизия, bishkek"},
	{"TJ", "Таджикистан", "tajikistan, таджикистан"},
	{"DE", "Германия", "germany, германия, frankfurt, франкфурт, berlin, берлин, munich, мюнхен, nuremberg, falkenstein"},
	{"NL", "Нидерланды", "netherlands, нидерланды, amsterdam, амстердам, holland, голландия"},
	{"GB", "Великобритания", "uk, united kingdom, великобритания, britain, england, london, лондон"},
	{"US", "США", "usa, сша, united states, america, америка, new york, los angeles, chicago, dallas, miami, seattle, ashburn, phoenix, atlanta, denver, portland, silicon"},
	{"FR", "Франция", "france, франция, paris, париж"},
	{"PL", "Польша", "poland, польша, warsaw, варшава"},
	{"CZ", "Чехия", "czech, czechia, чехия, prague, прага"},
	{"AT", "Австрия", "austria, австрия, vienna, вена"},
	{"CH", "Швейцария", "switzerland, швейцария, zurich, цюрих, geneva"},
	{"SE", "Швеция", "sweden, швеция, stockholm, стокгольм"},
	{"NO", "Норвегия", "norway, норвегия, oslo, осло"},
	{"DK", "Дания", "denmark, дания, copenhagen, копенгаген"},
	{"FI", "Финляндия", "finland, финляндия, helsinki, хельсинки"},
	{"ES", "Испания", "spain, испания, madrid, мадрид, barcelona"},
	{"IT", "Италия", "italy, италия, milan, милан, rome, рим"},
	{"PT", "Португалия", "portugal, португалия, lisbon, лиссабон"},
	{"BE", "Бельгия", "belgium, бельгия, brussels, брюссель"},
	{"IE", "Ирландия", "ireland, ирландия, dublin, дублин"},
	{"IS", "Исландия", "iceland, исландия, reykjavik, рейкьявик"},
	{"LU", "Люксембург", "luxembourg, люксембург"},
	{"EE", "Эстония", "estonia, эстония, tallinn, таллин"},
	{"LV", "Латвия", "latvia, латвия, riga, рига"},
	{"LT", "Литва", "lithuania, литва, vilnius, вильнюс"},
	{"RO", "Румыния", "romania, румыния, bucharest, бухарест"},
	{"BG", "Болгария", "bulgaria, болгария, sofia, софия"},
	{"HU", "Венгрия", "hungary, венгрия, budapest, будапешт"},
	{"SK", "Словакия", "slovakia, словакия, bratislava"},
	{"HR", "Хорватия", "croatia, хорватия, zagreb"},
	{"RS", "Сербия", "serbia, сербия, belgrade, белград"},
	{"GR", "Греция", "greece, греция, athens, афины"},
	{"TR", "Турция", "turkey, турция, türkiye, istanbul, стамбул, ankara"},
	{"CY", "Кипр", "cyprus, кипр"},
	{"MT", "Мальта", "malta, мальта"},
	{"AL", "Албания", "albania, албания"},
	{"ME", "Черногория", "montenegro, черногория"},
	{"MK", "Северная Македония", "macedonia, македония"},
	{"BA", "Босния", "bosnia, босния"},
	{"SI", "Словения", "slovenia, словения"},
	{"AE", "ОАЭ", "uae, оаэ, emirates, dubai, дубай"},
	{"IL", "Израиль", "israel, израиль, tel aviv"},
	{"SA", "Саудовская Аравия", "saudi, саудовская"},
	{"QA", "Катар", "qatar, катар, doha"},
	{"EG", "Египет", "egypt, египет, cairo"},
	{"ZA", "ЮАР", "south africa, юар, johannesburg"},
	{"NG", "Нигерия", "nigeria, нигерия"},
	{"KE", "Кения", "kenya, кения"},
	{"IN", "Индия", "india, индия, mumbai, мумбаи, delhi, дели"},
	{"PK", "Пакистан", "pakistan, пакистан"},
	{"BD", "Бангладеш", "bangladesh, бангладеш"},
	{"TH", "Таиланд", "thailand, таиланд, bangkok, бангкок"},
	{"VN", "Вьетнам", "vietnam, вьетнам, hanoi"},
	{"ID", "Индонезия", "indonesia, индонезия, jakarta, джакарта"},
	{"MY", "Малайзия", "malaysia, малайзия, kuala lumpur"},
	{"SG", "Сингапур", "singapore, сингапур"},
	{"PH", "Филиппины", "philippines, филиппины, manila"},
	{"JP", "Япония", "japan, япония, tokyo, токио, osaka, осака"},
	{"KR", "Корея", "korea, корея, seoul, сеул"},
	{"HK", "Гонконг", "hong kong, гонконг, hongkong"},
	{"TW", "Тайвань", "taiwan, тайвань, taipei, тайбэй"},
	{"CN", "Китай", "china, китай, beijing, shanghai"},
	{"MN", "Монголия", "mongolia, монголия"},
	{"AU", "Австралия", "australia, австралия, sydney, сидней, melbourne"},
	{"NZ", "Новая Зеландия", "new zealand, новая зеландия, auckland"},
	{"CA", "Канада", "canada, канада, toronto, торонто, montreal, vancouver"},
	{"MX", "Мексика", "mexico, мексика"},
	{"BR", "Бразилия", "brazil, бразилия, sao paulo"},
	{"AR", "Аргентина", "argentina, аргентина, buenos aires"},
	{"CL", "Чили", "chile, чили, santiago"},
	{"CO", "Колумбия", "colombia, колумбия"},
	{"PE", "Перу", "peru, перу"},
	{"IR", "Иран", "iran, иран"},
	{"IQ", "Ирак", "iraq, ирак"},
}

var (
	countryByCode  = map[string]Country{}
	countryAliases []struct {
		toks []string
		c    Country
	}
)

func init() {
	for _, d := range countryDefs {
		c := Country{Code: d.code, Name: d.name, Flag: flagOf(d.code)}
		countryByCode[d.code] = c
		for _, a := range strings.Split(d.aliases, ",") {
			a = strings.TrimSpace(a)
			if a == "" {
				continue
			}
			countryAliases = append(countryAliases, struct {
				toks []string
				c    Country
			}{nameTokens(a), c})
		}
	}
	// Longer phrases first so "hong kong" beats "hong", "new york" beats "york".
	sort.SliceStable(countryAliases, func(i, j int) bool {
		if len(countryAliases[i].toks) != len(countryAliases[j].toks) {
			return len(countryAliases[i].toks) > len(countryAliases[j].toks)
		}
		return len(strings.Join(countryAliases[i].toks, " ")) > len(strings.Join(countryAliases[j].toks, " "))
	})
}

// nameTokens splits a node name into lowercase letter/digit tokens.
func nameTokens(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// flagCode extracts an ISO code from a flag emoji in the name, if present.
func flagCode(name string) string {
	rs := []rune(name)
	for i := 0; i+1 < len(rs); i++ {
		a, b := rs[i], rs[i+1]
		if a >= 0x1F1E6 && a <= 0x1F1FF && b >= 0x1F1E6 && b <= 0x1F1FF {
			return string([]byte{byte('A' + a - 0x1F1E6), byte('A' + b - 0x1F1E6)})
		}
	}
	return ""
}

// CountryOf determines a node's country from its display name:
// flag emoji → whole-token ISO code → city/country alias phrases.
func CountryOf(name string) Country {
	if code := flagCode(name); code != "" {
		if c, ok := countryByCode[code]; ok {
			return c
		}
		return Country{Code: code, Name: code, Flag: flagOf(code)}
	}
	toks := nameTokens(name)
	for _, t := range toks {
		if len(t) == 2 {
			if c, ok := countryByCode[strings.ToUpper(t)]; ok {
				return c
			}
		}
	}
	for _, a := range countryAliases {
		if len(a.toks) == 0 || len(a.toks) > len(toks) {
			continue
		}
		for i := 0; i+len(a.toks) <= len(toks); i++ {
			match := true
			for k := range a.toks {
				if toks[i+k] != a.toks[k] {
					match = false
					break
				}
			}
			if match {
				return a.c
			}
		}
	}
	return UnknownCountry
}
