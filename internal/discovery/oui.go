package discovery

import (
	"fmt"
	"strconv"
	"strings"
)

// DeviceKind categorizes a discovered device for icons and grouping hints.
const (
	KindUnknown  = ""
	KindApple    = "apple"
	KindPhone    = "phone"
	KindComputer = "computer"
	KindTV       = "tv"
	KindGaming   = "gaming"
	KindAudio    = "audio"
	KindCamera   = "camera"
	KindIoT      = "iot"
	KindNetwork  = "network"
	KindServer   = "server"
	KindPrinter  = "printer"
)

// VendorInfo holds the manufacturer name and default device kind for an IEEE OUI prefix.
type VendorInfo struct {
	Vendor string
	Kind   string
}

// NormalizeMAC parses a MAC address in colon, hyphen, or dot format (including
// macOS arp output that drops leading zeros like "a:b:cc:d:ee:ff") and returns
// canonical lowercase "aa:bb:cc:dd:ee:ff", or "" if invalid/broadcast/incomplete.
func NormalizeMAC(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" || s == "(incomplete)" || s == "<incomplete>" {
		return ""
	}
	var parts []string
	switch {
	case strings.Contains(s, ":"):
		parts = strings.Split(s, ":")
	case strings.Contains(s, "-"):
		parts = strings.Split(s, "-")
	default:
		return ""
	}
	if len(parts) != 6 {
		return ""
	}
	var octets [6]uint8
	allZero := true
	allFF := true
	for i, p := range parts {
		if len(p) == 0 || len(p) > 2 {
			return ""
		}
		v, err := strconv.ParseUint(p, 16, 8)
		if err != nil {
			return ""
		}
		octets[i] = uint8(v)
		if v != 0 {
			allZero = false
		}
		if v != 0xff {
			allFF = false
		}
	}
	// Ignore empty/all-zero, broadcast, and IPv4/IPv6 multicast MACs.
	if allZero || allFF || (octets[0]&0x01) != 0 {
		return ""
	}
	return fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x",
		octets[0], octets[1], octets[2], octets[3], octets[4], octets[5])
}

// IsRandomizedMAC reports whether a canonical MAC address has the locally
// administered unicast bit set (bit 1 of the first octet, used by iOS/Android/macOS
// Private Wi-Fi Address and Windows Random Hardware Addresses).
func IsRandomizedMAC(mac string) bool {
	norm := NormalizeMAC(mac)
	if norm == "" {
		return false
	}
	v, err := strconv.ParseUint(norm[:2], 16, 8)
	if err != nil {
		return false
	}
	return (v & 0x02) != 0
}

// LookupVendor resolves a MAC address to its hardware vendor and default device kind.
// If the MAC uses a locally-administered randomized address, vendor is "Private MAC"
// and randomized is true.
func LookupVendor(mac string) (vendor string, kind string, randomized bool) {
	norm := NormalizeMAC(mac)
	if norm == "" {
		return "", KindUnknown, false
	}
	prefix := strings.ToUpper(norm[0:2] + norm[3:5] + norm[6:8])
	if info, ok := ouiTable[prefix]; ok {
		return info.Vendor, info.Kind, false
	}
	if IsRandomizedMAC(norm) {
		return "Private MAC", KindUnknown, true
	}
	return "", KindUnknown, false
}

// InferDeviceKind refines a device kind using both the discovered hostname and
// OUI-derived default kind. Hostname hints take precedence when specific.
func InferDeviceKind(hostname, vendor, ouiKind string) string {
	h := strings.ToLower(strings.TrimSpace(hostname))
	v := strings.ToLower(strings.TrimSpace(vendor))

	if h != "" {
		switch {
		case containsAny(h, "iphone", "ipad", "ipod", "pixel-", "pixel.", "galaxy", "oneplus", "android-", "redmi", "xiaomi-phone", "moto-"):
			return KindPhone
		case containsAny(h, "apple-tv", "appletv", "roku", "chromecast", "firetv", "fire-tv", "shield", "bravia", "lgwebos", "webos", "tizen", "vizio", "smarttv", "smart-tv", "samsung-tv", "living-room-tv", "bedroom-tv"):
			return KindTV
		case containsAny(h, "playstation", "ps4", "ps5", "xbox", "nintendo", "switch", "steamdeck", "steam-deck"):
			return KindGaming
		case containsAny(h, "homepod", "sonos", "echo", "alexa", "bose", "soundbar", "speaker", "audio"):
			return KindAudio
		case containsAny(h, "ring", "camera", "cam-", "-cam", "doorbell", "wyze", "arlo", "eufy", "blink", "reolink", "unifi-protect", "g4-", "g5-"):
			return KindCamera
		case containsAny(h, "printer", "laserjet", "officejet", "deskjet", "epson", "brother", "canon-", "xerox", "cups"):
			return KindPrinter
		case containsAny(h, "router", "gateway", "unifi", "udm", "usg", "uap", "usw", "switch-", "access-point", "eero", "orbi", "deco", "mikrotik", "opnsense", "pfsense", "openwrt"):
			return KindNetwork
		case containsAny(h, "raspi", "raspberrypi", "raspberry", "synology", "diskstation", "qnap", "nas", "truenas", "freenas", "unraid", "proxmox", "pve", "esxi", "homelab", "server", "ubuntu", "debian", "fedora", "docker", "k3s", "k8s", "blockerd", "pihole"):
			return KindServer
		case containsAny(h, "hue", "shelly", "tasmota", "esphome", "esp_", "esp-", "tuya", "ecobee", "nest", "thermostat", "roomba", "roborock", "meross", "kasa", "tapo", "lifx", "aqara", "switchbot", "myq", "garage", "sprinkler", "rachio", "tesla", "rivian", "smartplug", "bulb", "sensor"):
			return KindIoT
		case containsAny(h, "macbook", "imac", "mac-mini", "macmini", "mac-studio", "macstudio", "mac-pro", "mbp", "mba", "thinkpad", "xps", "surface", "desktop", "laptop", "workstation", "pc-", "-pc", "chromebook"):
			return KindComputer
		}
	}

	if ouiKind != "" {
		return ouiKind
	}

	switch {
	case strings.Contains(v, "apple"):
		return KindApple
	case strings.Contains(v, "ring") || strings.Contains(v, "arlo") || strings.Contains(v, "wyze") || strings.Contains(v, "reolink"):
		return KindCamera
	case strings.Contains(v, "sonos") || strings.Contains(v, "bose"):
		return KindAudio
	case strings.Contains(v, "roku") || strings.Contains(v, "vizio") || strings.Contains(v, "lg"):
		return KindTV
	case strings.Contains(v, "nintendo") || strings.Contains(v, "sony"):
		return KindGaming
	case strings.Contains(v, "raspberry") || strings.Contains(v, "synology") || strings.Contains(v, "qnap") || strings.Contains(v, "supermicro"):
		return KindServer
	case strings.Contains(v, "ubiquiti") || strings.Contains(v, "cisco") || strings.Contains(v, "netgear") || strings.Contains(v, "tp-link") || strings.Contains(v, "mikrotik") || strings.Contains(v, "eero"):
		return KindNetwork
	case strings.Contains(v, "brother") || strings.Contains(v, "epson") || strings.Contains(v, "canon"):
		return KindPrinter
	case strings.Contains(v, "espressif") || strings.Contains(v, "tuya") || strings.Contains(v, "shelly") || strings.Contains(v, "philips") || strings.Contains(v, "ecobee"):
		return KindIoT
	}
	return KindUnknown
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// ouiTable maps uppercase 6-character IEEE OUI prefixes to common consumer,
// homelab, IoT, networking, and enterprise device manufacturers.
var ouiTable = map[string]VendorInfo{}

func init() {
	register := func(vendor, kind string, prefixes ...string) {
		info := VendorInfo{Vendor: vendor, Kind: kind}
		for _, p := range prefixes {
			ouiTable[strings.ToUpper(p)] = info
		}
	}

	// Apple (Mac, iPhone, iPad, Apple TV, HomePod)
	register("Apple", KindApple,
		"000393", "000502", "000A27", "000A95", "000D93", "0010FA", "001124", "001451",
		"0016CB", "0017F2", "0019E3", "001B63", "001CB3", "001D4F", "001E52", "001EC2",
		"001F5B", "001FF3", "0021E9", "002241", "002312", "002332", "00236C", "0023DF",
		"002436", "002500", "00254B", "0025BC", "002608", "00264A", "0026B0", "0026BB",
		"003065", "003EE1", "0050E4", "0056CD", "006171", "006D52", "008865", "00B362",
		"00C610", "00CDFE", "00DB70", "00F4B9", "00F76F", "040CCE", "041552", "042665",
		"04489A", "044BED", "0452F3", "045453", "0469F8", "04D3CF", "04DB56", "04E536",
		"04F13E", "04F7E4", "080007", "086698", "086D41", "087045", "087402", "08F4AB",
		"0C1539", "0C3021", "0C3E9F", "0C4DE9", "0C5101", "0C74C2", "0C771A", "0CBC9F",
		"0CD746", "101C0C", "1040F3", "10417F", "1093E9", "1094BB", "109ADD", "10DDB1",
		"14109F", "14205E", "145A05", "147DC5", "148FC6", "149877", "1499E2", "14BD61",
		"14C213", "182032", "183451", "186590", "18AF61", "18AF8F", "18E7F4", "18EE69",
		"18F1D8", "18F643", "1C1AC0", "1C36BB", "1C5CF2", "1C9148", "1CABA7", "1CE62B",
		"203CAE", "2078F0", "207D74", "20A2E4", "20AB37", "20C9D0", "241EEB", "24240E",
		"245BEB", "24A074", "24A2E1", "24AB81", "24E314", "24F094", "24F677", "280B5C",
		"283737", "285AEB", "286A48", "286ABA", "286AB8", "28A02B", "28CFE9", "28CFDA",
		"28E02C", "28E14C", "28E7CF", "28ED6A", "28F076", "2C1F23", "2C200B", "2C3361",
		"2C61F6", "2CB43A", "2CBE08", "2CF0A2", "2CF0EE", "3010E4", "3035AD", "30636B",
		"3090AB", "30F7C5", "34159E", "34363B", "3451C9", "34A395", "34AB37", "34C059",
		"34E2FD", "380F4A", "38484C", "3866F0", "3871DE", "38892C", "38B54D", "38C986",
		"38CA84", "38F9D3", "3C0630", "3C0754", "3C15C2", "3C22FB", "3C2EFF", "3CAB8E",
		"3CD0F8", "3CE072", "403004", "40331A", "403CFC", "404D7F", "406C8F", "40831D",
		"4098AD", "40A6D9", "40B395", "40CBC0", "40D32D", "440010", "442A60", "444C0C",
		"44D884", "44FB42", "483B38", "48437C", "4860BC", "48746E", "48A195", "48BF6B",
		"48D705", "48E9F1", "4C3275", "4C57CA", "4C74BF", "4C7C5F", "4C8D79", "4CB199",
		"503237", "507A55", "5082D5", "50BC96", "50EAD6", "542696", "5433CB", "544E90",
		"54724F", "549963", "54AE27", "54E43A", "54EAA8", "581FAA", "58404E", "5855CA",
		"58B035", "5C5948", "5C8D4E", "5C95AE", "5C969D", "5C97F3", "5CADCF", "5CF5DA",
		"5CF7E6", "5CF938", "600308", "60334B", "606944", "608C4A", "609217", "60C547",
		"60D9C7", "60F445", "60F81D", "60FA1D", "60FB42", "60FEC5", "64200C", "644BC3",
		"6476BA", "649ABE", "64A3CB", "64A5C3", "64B0A6", "64B9E8", "64E682", "680927",
		"685B35", "68644B", "68967B", "689C70", "68A86D", "68AB1E", "68AE20", "68D93C",
		"68DBCA", "68FB7E", "68FEF7", "6C19C0", "6C3E6D", "6C4008", "6C4D73", "6C709F",
		"6C72E7", "6C8DC1", "6C94F8", "6C96CF", "6CAB31", "701124", "7014A6", "703EAC",
		"70480F", "705681", "7073CB", "7081EB", "70A2B3", "70CD60", "70DEE2", "70E72C",
		"70ECE4", "70F087", "741BB2", "748114", "748D08", "74E1B6", "74E2F5", "7831C1",
		"783A84", "784F43", "7867D7", "786C1C", "787B8A", "787E61", "78886D", "789F70",
		"78A3E4", "78CA39", "78D75F", "78FD94", "7C0191", "7C04D0", "7C11BE", "7C5049",
		"7C6D62", "7C6DF8", "7CC3A1", "7CC537", "7CD1C3", "7CF05F", "7CFADF", "80006E",
		"804971", "808223", "80929F", "80B03D", "80BE05", "80D605", "80E650", "80EA96",
		"80EDAF", "842999", "843835", "84788B", "848506", "8489AD", "848E0C", "84A134",
		"84B153", "84FCFE", "881FA1", "885395", "8863DF", "88665A", "8866A5", "88C663",
		"88CB87", "88E87F", "8C006D", "8C2937", "8C2DAA", "8C5877", "8C7B9D", "8C7C92",
		"8C8590", "8C8EF2", "8C8FE9", "8CFA61", "9027E4", "903C92", "9060F1", "907240",
		"90840D", "908D6C", "90B0ED", "90B21F", "90B931", "90C1C6", "90FD61", "949426",
		"94BF2D", "94E96A", "94F6A3", "9801A7", "9803D8", "9810E8", "985AEB", "98B8E3",
		"98CA33", "98D6BB", "98E0D9", "98F0AB", "98FE94", "9C04EB", "9C207B", "9C293F",
		"9C35EB", "9C4FDA", "9C84BF", "9C8BA0", "9CE65E", "9CF387", "9CF48E", "A01828",
		"A03BE3", "A04EA7", "A07817", "A0999B", "A0D795", "A0EDCD", "A43135", "A45E60",
		"A46706", "A483E7", "A4B197", "A4B805", "A4C361", "A4D18C", "A4D1D2", "A4E975",
		"A4F1E8", "A82066", "A851AB", "A85B78", "A85C2C", "A860B6", "A8667F", "A886DD",
		"A88808", "A88E24", "A8968A", "A8BBCE", "A8BE27", "A8FAD8", "AC1F74", "AC293A",
		"AC3C0B", "AC61EA", "AC7F3E", "AC87A3", "ACBC32", "ACCF5C", "ACE4B5", "ACFDCE",
		"B019C6", "B03495", "B065BD", "B0702D", "B09FBA", "B418D1", "B44BD2", "B48B19",
		"B4F0AB", "B4F61C", "B8098A", "B817C2", "B841A4", "B844D9", "B853AC", "B85D0A",
		"B8634D", "B8782E", "B88D12", "B8C111", "B8C75D", "B8E856", "B8F6B1", "B8FF61",
		"BC3BAF", "BC4CC4", "BC52B7", "BC5436", "BC6778", "BC6C21", "BC926B", "BC9FEF",
		"BCD074", "BCE143", "BCFED9", "C01ADA", "C06394", "C0847D", "C09F42", "C0A53E",
		"C0B658", "C0CCFB", "C0CECD", "C0D012", "C0F2FB", "C42C03", "C81EE7", "C82A14",
		"C8334B", "C869CD", "C86F1D", "C88550", "C8B5B7", "C8BCC8", "C8D083", "C8E0EB",
		"C8F650", "CC088D", "CC08E0", "CC20E8", "CC25EF", "CC29F5", "CC4463", "CC785F",
		"CCC760", "CCD281", "CCF9E8", "D0034B", "D023DB", "D02598", "D03311", "D04F7E",
		"D0817A", "D0A637", "D0C5F3", "D0D2B0", "D0E140", "D4619D", "D461DA", "D49A20",
		"D4DC09", "D4F46F", "D8004D", "D81D72", "D83062", "D88F76", "D89695", "D89E3F",
		"D8A25E", "D8BB2C", "D8CF9C", "D8D1CB", "DC0C5C", "DC2B2A", "DC2B61", "DC3714",
		"DC415F", "DC56E7", "DC86D8", "DC9B9C", "DCA4CA", "DCA904", "DCD3A2", "DCE55B",
		"E0338E", "E05F45", "E06678", "E0ACCB", "E0B52D", "E0B9BA", "E0C767", "E0C97A",
		"E0F5C6", "E0F847", "E425E7", "E42B34", "E48B7F", "E498D6", "E49A79", "E4C63D",
		"E4CE8F", "E4E0A6", "E4E4AB", "E8040B", "E80688", "E8802E", "E88D28", "E8B2AC",
		"EC3586", "EC852F", "ECADB8", "F01898", "F02475", "F07960", "F0989D", "F099BF",
		"F0B479", "F0CBA1", "F0D1A9", "F0DBE2", "F0DCE2", "F0F61C", "F40F24", "F41BA1",
		"F431C3", "F437B7", "F45C89", "F4F15A", "F4F951", "F81EDF", "F82793", "F83880",
		"F84D89", "F86214", "F895EA", "F8E94E", "FC253F", "FC2A9C", "FCD848", "FCE998",
		"FCFC48",
	)

	// Raspberry Pi Foundation / Trading
	register("Raspberry Pi", KindServer,
		"B827EB", "DCA632", "E45F01", "D83ADD", "2CCF67", "28CDC1", "88A29E",
	)

	// Ring (Doorbells & Cameras)
	register("Ring", KindCamera,
		"343EA4", "54E019", "649A63", "7440BE", "90486C", "9C7613", "A03E6B",
		"B009DA", "C4DBAD", "CC3B59", "D43639", "F4F5DB", "501479", "242B50",
	)

	// Amazon (Echo, Fire TV, Kindle, Blink)
	register("Amazon", KindIoT,
		"00FC8B", "0C47C9", "10AE60", "18742E", "244C07", "34D270", "38F73D",
		"40A2DB", "40B4CD", "44650D", "4CEFC0", "50DCE7", "50F5DA", "6837E9",
		"6854FD", "689A87", "747548", "74C246", "78E103", "84D6D0", "8871E5",
		"A002DC", "AC63BE", "B47C9C", "C83DD4", "CC9E00", "DCF505", "F0272D",
		"F08173", "F0D2F1", "FC65DE", "FCA183", "6C5697", "48A493",
	)

	// Google & Nest
	register("Google", KindIoT,
		"001A11", "18B430", "1C53F9", "20DFB9", "30FD38", "3C5AB4", "44070B",
		"48D6D5", "546009", "641666", "6C21A2", "703ACB", "7C2EBD", "883D24",
		"9495A0", "94EB2C", "A47733", "B4F7A1", "CC3ADF", "D4F547", "D86C63",
		"E4F042", "E89F80", "F40304", "F4F5D8", "F4F5E8", "F80F41", "F88FCA",
	)

	// Samsung (Phones, Tablets, Smart TVs)
	register("Samsung", KindPhone,
		"000278", "0007AB", "001247", "001377", "001599", "001632", "0017C9",
		"001A8A", "001D25", "001EE1", "002119", "002339", "002454", "002566",
		"002637", "04180F", "0808C2", "08373D", "08D42B", "0C1420", "0C715D",
		"101DC0", "103B59", "1449E0", "1489FD", "18227E", "183A2D", "1C5A3E",
		"1C62B8", "2013E0", "206432", "244B81", "28987B", "28BAB5", "2C4401",
		"301966", "3423BA", "34BE00", "380197", "38AA3C", "3C5A37", "400E85",
		"444E1A", "4844F7", "4C3C16", "5001BB", "503275", "50A4C8", "50B7C3",
		"5440AD", "54880E", "5C0A5B", "5C3C27", "60AF6D", "64B310", "684898",
		"6C2F2C", "70F927", "74458A", "78471D", "78BD3B", "7C0BC6", "8018A7",
		"8425DB", "8455A5", "88329B", "8C71F8", "90187C", "94350A", "9463D1",
		"9852B1", "9C0298", "A00798", "A4EB D3", "A80600", "AC3613", "B047BF",
		"B43A28", "B4EF39", "B85E7B", "BC1485", "BC4486", "BC72B1", "C09727",
		"C44202", "C4731E", "C819F7", "C8BA94", "CC07AB", "D022BE", "D059E4",
		"D087E2", "D487D8", "D890E8", "DC7144", "E09971", "E4121D", "E458E7",
		"E8508B", "EC1F72", "F025B7", "F409D8", "F4428F", "F8042E", "FC1910",
	)

	// Synology & QNAP (NAS / Servers)
	register("Synology", KindServer,
		"001132", "9009D0",
	)
	register("QNAP", KindServer,
		"00089B", "245EBE",
	)

	// Ubiquiti / UniFi
	register("Ubiquiti", KindNetwork,
		"00156D", "002722", "0418D6", "18E829", "245A4C", "24A43C", "44D9E7",
		"602232", "687251", "68D79A", "70A741", "7483C2", "74ACB9", "784558",
		"788A20", "802AA8", "9C05D6", "AC8BA9", "B4FBE4", "D021F9", "DC9FDB",
		"E063DA", "F09FC2", "FC ECDA",
	)

	// TP-Link / Kasa / Tapo
	register("TP-Link", KindNetwork,
		"001D0F", "0023CD", "002719", "10FEED", "14CC20", "14CF92", "18A6F7",
		"1C3BF3", "2887BA", "30B5C2", "34E894", "3C846A", "403F8C", "50C7BF",
		"54AF97", "5CE931", "6032B1", "647002", "68FF7B", "6C5AB0", "704F57",
		"788CB5", "8416F9", "90F652", "98DAC4", "A0F3C1", "AC84C6", "B04E26",
		"B09575", "B0BE76", "C006C3", "C025E9", "C46E1F", "C83A35", "D46E0E",
		"D807B6", "D84732", "E4C32A", "E894F6", "EC086B", "F4F26D", "F81A67",
	)

	// Netgear
	register("Netgear", KindNetwork,
		"00095B", "000FB5", "00146C", "00184D", "001B2F", "001E2A", "001F33",
		"00223F", "0024B2", "0026F2", "08BD43", "100C6B", "10DA43", "204E7F",
		"28C68E", "2CB05D", "30469A", "4494FC", "4C60DE", "6CB0CE", "841B5E",
		"9C3DCF", "A00460", "A021B7", "A040A0", "A42B8C", "B03956", "B07FB9",
		"C03F0E", "C40415", "C43DC7", "CC40D0", "E0469A", "E091F5", "E4F4C6",
	)

	// ASUS
	register("ASUS", KindNetwork,
		"000C6E", "000EA6", "00112F", "0013D4", "0015F2", "001731", "0018F3",
		"001A92", "001BFC", "001D60", "001E8C", "001FC6", "002215", "002354",
		"00248C", "002618", "049226", "08606E", "10BF48", "10C37B", "14DAE9",
		"1C872C", "20CF30", "2C4D54", "2C56DC", "2CFDA1", "305A3A", "3085A9",
		"382C4A", "38D547", "40167E", "485B39", "50465D", "5404A6", "6045CB",
		"704D7B", "708BCD", "74D02B", "88D7F6", "90E6BA", "AC220B", "AC9E17",
		"B06EBF", "BC EE7B", "C86000", "D017C2", "D45D64", "D850E6", "E03F49",
		"F02F74", "F46D04", "F832E4",
	)

	// Cisco / Linksys / Meraki / MikroTik / Eero
	register("Cisco", KindNetwork,
		"00000C", "000142", "000143", "000BBE", "001BD5", "0023EB", "00260B",
		"005056", "188B9D", "2C3ECF", "5897BD", "6C9CED", "88F031", "B0AA77",
	)
	register("Linksys", KindNetwork,
		"000625", "000C41", "000F66", "001217", "001310", "0014BF", "0016B6",
		"001839", "0018F8", "001A70", "001C10", "001D7E", "001EE5", "002129",
		"00226B", "002369", "00259C", "149182", "20AA4B", "586D8F", "687F74",
		"98FC11", "C05627", "C8D719", "E89F80",
	)
	register("MikroTik", KindNetwork,
		"000C42", "085531", "18FD74", "2CC81B", "488F5A", "4C5E0C", "64D154",
		"6C3B6B", "744D28", "B869F4", "C4AD34", "CC2DE0", "D401C3", "D4CA6D",
		"DC2C6E", "E48D8C",
	)
	register("Eero", KindNetwork,
		"2C3033", "305714", "50F14A", "58B3FC", "6038E0", "70B13D", "80691A",
		"9C50D1", "CC7B5C", "E0B55F",
	)

	// Smart Home & IoT (Espressif, Tuya, Shelly, Philips Hue, Ecobee, Sonos, Roku, iRobot)
	register("Espressif", KindIoT,
		"083AF2", "10521C", "18FE34", "240AC4", "2462AB", "246F28", "24A160",
		"24D7EB", "2C3AE8", "30AEA4", "348518", "3C6105", "3C71BF", "40F520",
		"483FDA", "4C11AE", "4C7525", "5443B2", "58BF25", "5CCF7F", "600194",
		"68C63A", "70B8F6", "7C9EBD", "807D3A", "840D8E", "84CCA8", "84F3EB",
		"8CAA B5", "94B555", "94B97E", "98CDAC", "9C9C1F", "A020A6", "A47B9D",
		"A4CF12", "A8032A", "AC67B2", "B4E62D", "BC DD C2", "C44F33", "C45BBE",
		"C82B96", "CC50E3", "D8A01D", "D8BFC0", "DC4F22", "E09806", "E8DB84",
		"ECFAB C", "F008D1", "F4CFA2",
	)
	register("Tuya", KindIoT,
		"10D561", "1869D8", "381F8D", "508A06", "68572D", "708976", "84E342",
		"A09208", "D81F12", "DC4F22",
	)
	register("Philips Hue", KindIoT,
		"001788", "ECB5FA",
	)
	register("Ecobee", KindIoT,
		"446132",
	)
	register("iRobot", KindIoT,
		"501479", "74C63B", "80A589", "F0F0A4",
	)
	register("Wyze", KindCamera,
		"2CAA8E", "7C78B2", "A4DA22", "D03F27",
	)
	register("Arlo", KindCamera,
		"2C3033", "9C3DCF", "B07FB9", "CC40D0",
	)
	register("Sonos", KindAudio,
		"000E58", "347E5C", "48A6B8", "542A1B", "5CAAFD", "7828CA", "949F3E",
		"B8E937", "C43875", "F0F6C1",
	)
	register("Bose", KindAudio,
		"000C8A", "0452C7", "08DF1F", "2C41A1", "4C875D", "60ABD2", "785E7E",
		"A40450", "C87B23", "E458BC",
	)
	register("Roku", KindTV,
		"000D4B", "080581", "105932", "20EFBD", "84EAED", "AC3A7A", "B0A737",
		"B83E59", "C83A6B", "CC6DA0", "D04D2C", "D83134", "DC3A5E",
	)
	register("LG", KindTV,
		"001C62", "001E75", "001F6B", "0022A9", "002483", "0025E5", "0026E2",
		"10683F", "14C913", "203DBD", "2C598A", "34FC EF", "388C50", "3CBD3E",
		"40B0FA", "58A2B5", "64995D", "6C2408", "785DC8", "7C1C4E", "88C9D0",
		"A816B2", "A823FE", "B4E62A", "BC8CCD", "C4366C", "C8028F", "CC2D83",
		"D013FD", "E85B5B", "F80CF3",
	)
	register("Vizio", KindTV,
		"00199D", "2C6FC9", "3059B7", "34C731", "681401", "74428B", "A48D3B",
		"C4143C",
	)

	// Gaming & Entertainment (Sony, Nintendo, Microsoft, Nvidia)
	register("Sony", KindGaming,
		"00014A", "00041F", "0013A9", "0015C1", "0019C5", "001D0D", "001FA7",
		"0024BE", "04766E", "280DFC", "30F9ED", "544249", "709E29", "78C881",
		"A8E3EE", "B4527E", "BC60A7", "C863F1", "D44B5E", "F8461C", "FC0FE6",
	)
	register("Nintendo", KindGaming,
		"0009BF", "001656", "0017AB", "00191D", "0019FD", "001AE9", "001B7A",
		"001BEA", "001CBE", "001DBC", "001EA9", "001F32", "001FC5", "002147",
		"0021BD", "00224C", "0022AA", "0022D7", "002331", "0023CC", "00241E",
		"002444", "0024F3", "0025A0", "002659", "0403D6", "182A7B", "2C10C1",
		"34AF2C", "40D28A", "40F407", "582F40", "58BDA3", "606BFF", "78A2A0",
		"7CBB8A", "8CCDE8", "98415C", "98B6E9", "9CE635", "A438CC", "A45C27",
		"A4C0E1", "B8AE6E", "CC9E00", "CCFB65", "D86BF7", "DC68EB", "E00C7F",
		"E0E751", "E84ECE",
	)
	register("Microsoft", KindComputer,
		"0003FF", "000D3A", "00125A", "00155D", "0017FA", "001DD8", "002248",
		"0025AE", "0050F2", "0C3526", "281878", "3059B7", "4886E8", "501AC5",
		"5882A8", "6045BD", "7C1E52", "7CED8D", "985FD3", "B4AE2B", "C83F26",
		"CC4B73", "D481D7", "DC B4 C4", "E09806", "F01DBC",
	)
	register("NVIDIA", KindTV,
		"00044B", "48B02D",
	)

	// Computers, NICs, Virtualization & Servers
	register("Intel", KindComputer,
		"0002B3", "000347", "000423", "0007E9", "000CF1", "000E0C", "000E35",
		"001111", "0012F0", "001302", "001320", "0013CE", "0013E8", "001500",
		"001517", "00166F", "001676", "0016EA", "0016EB", "0018DE", "0019D1",
		"0019D2", "001B21", "001B77", "001CBF", "001CC0", "001DE0", "001DE1",
		"001E64", "001E65", "001E67", "001F3B", "001F3C", "0020E0", "00215C",
		"00215D", "00216A", "00216B", "0022FA", "0022FB", "002314", "002315",
		"0024D6", "0024D7", "0026C6", "0026C7", "002710", "04D3B0", "08D40C",
		"0C5415", "0C8BFD", "1002B5", "14AB C5", "183DAF", "185E0F", "1C697A",
		"2016B9", "247703", "28B2BD", "340286", "3413E8", "34E6AD", "38BA F8",
		"3C970E", "3CA9F4", "40A3CC", "448500", "484520", "4851B7", "4C3488",
		"4C796E", "5076AF", "54271E", "5891CF", "5C514F", "5CC5D4", "5CE0C5",
		"605718", "606720", "648099", "6805CA", "6C2995", "6C8814", "74E50B",
		"78929C", "7C5CF8", "7C7A91", "8086F2", "809B20", "843A4B", "88532E",
		"8C705A", "8C8D28", "8CEC4B", "902E1C", "90E2BA", "94659C", "984FEE",
		"9C4E36", "9CB6D0", "A0369F", "A08869", "A088B4", "A0A8CD", "A402B9",
		"A434D9", "A44CC8", "A4C494", "A86BAD", "AC7289", "AC7BA1", "B0359F",
		"B46BFC", "B49691", "B808CF", "B88A60", "BC7737", "C48E8F", "C85B76",
		"CC2F71", "D05099", "D07E35", "D43D7E", "D46D6D", "D89EF3", "DC5360",
		"E09467", "E4A471", "E4B318", "E8B1FC", "EC0E C4", "F01FAF", "F0421C",
		"F077C3", "F48C50", "F81654", "F8633F", "FC7774",
	)
	register("Dell", KindComputer,
		"00065B", "000874", "000B DB", "000D56", "000F1F", "001143", "00123F",
		"001372", "001422", "0015C5", "0016F0", "00188B", "0019B9", "001AA0",
		"001C23", "001D09", "001E4F", "001EC9", "002170", "00219B", "002219",
		"0023AE", "0024E8", "002564", "0026B9", "141877", "14B31F", "14FEB5",
		"180373", "1866DA", "18A99B", "18DB F2", "18FB7B", "204747", "246E96",
		"24B6FD", "3417EB", "44A842", "509A4C", "549F35", "5C260A", "64006A",
		"74867A", "74E6E2", "782BCB", "7845C4", "801844", "842B2B", "847BEB",
		"848F69", "90B11C", "989096", "A41F72", "A4BA DB", "B083FE", "B4E10F",
		"B82A72", "B8AC6F", "B8CA3A", "BC305B", "C81F66", "D067E5", "D4AE52",
		"D4BE D9", "E0DB55", "EC F4BB", "F01FAF", "F04DA2", "F48E38", "F8B156",
		"F8BC12", "F8CA B8",
	)
	register("HP", KindComputer,
		"0001E6", "0001E7", "0002A5", "0004EA", "000802", "000883", "000A57",
		"000BCD", "000D9D", "000E7F", "000F20", "000F61", "001083", "0010E3",
		"00110A", "001185", "001279", "001321", "001438", "0014C2", "001560",
		"001635", "001708", "0017A4", "001871", "0018FE", "0019BB", "001A4B",
		"001B78", "001CC4", "001E0B", "001F29", "00215A", "002264", "00237D",
		"002481", "0025B3", "002655", "00306E", "0030C1", "0060B0", "082E5F",
		"101F74", "10604B", "1458D0", "18A905", "1CC1DE", "2C27D7", "2C4138",
		"2C44FD", "2C59E5", "2C768A", "308D99", "3464A9", "3863BB", "3C4A92",
		"3C5282", "3CD92B", "40A8F0", "441EA1", "443192", "480FCF", "5065F3",
		"5820B1", "5CB901", "645106", "68B599", "6C3BE5", "70106F", "78ACC0",
		"78E3B5", "78E7D1", "80C16E", "843497", "8851FB", "8CDCD4", "9457A5",
		"984BE1", "9C8E99", "9CB654", "A01D48", "A02BB8", "A0481C", "A08CFD",
		"A0D3C1", "A45D36", "B499BA", "B4B52F", "B8AF67", "C4346B", "C8CB B8",
		"CC3E5F", "D07E28", "D48564", "D4C9EF", "D89D67", "DC4A3E", "E4115B",
		"E83935", "EC8EB5", "EC9A74", "F0921C", "F4CE46", "FC15B4",
	)
	register("Lenovo", KindComputer,
		"00061B", "00092D", "0012FE", "0021CC", "1436C6", "207693", "28D244",
		"340286", "40B034", "503EAA", "54EE75", "60D9A0", "68F728", "705A0F",
		"74E543", "84A93E", "88708C", "8C1645", "98FA9B", "A41731", "C85B76",
		"C8DD C9", "E82AEA", "EC8914", "F0038C",
	)
	register("Realtek", KindComputer,
		"00E04C", "525400",
	)
	register("VMware", KindServer,
		"000569", "000C29", "001C14", "005056",
	)
	register("Proxmox / QEMU", KindServer,
		"525400", "BC2411",
	)
	register("Supermicro", KindServer,
		"002590", "0CC47A", "3CECEF", "AC1F6B",
	)

	// Printers (Brother, Epson, Canon)
	register("Brother", KindPrinter,
		"001BA9", "008077", "30055C", "3C2AF4", "54271E", "70188B", "9C305B",
		"B42200", "D4C94B",
	)
	register("Epson", KindPrinter,
		"000048", "0026AB", "08005A", "381A52", "44D244", "64EB8C", "9CE176",
		"A4D18C", "AC1826", "B0E892", "D49E3B", "F8D027",
	)
	register("Canon", KindPrinter,
		"000085", "001E8F", "180CAC", "2C9EF C", "349F7B", "60128B", "7438B7",
		"84BA3B", "888717", "9C32CE", "B01041", "C43655", "D8492F", "F48139",
	)

	// Normalize any accidental spaces in prefix literals above.
	for k, v := range ouiTable {
		clean := strings.ReplaceAll(k, " ", "")
		if clean != k {
			delete(ouiTable, k)
			ouiTable[clean] = v
		}
	}
}
