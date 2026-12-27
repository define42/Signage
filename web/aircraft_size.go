package main

import "strings"

// Keep an A320 (38 m) at the original size. Compress the range so small
// aircraft stay visible and widebodies don't obscure nearby traffic.
func aircraftIconScale(icaoType, category string) float64 {
	if metres := aircraftSizeMetres[strings.ToUpper(strings.TrimSpace(icaoType))]; metres > 0 {
		return max(0.65, min(1.6, 0.5+float64(metres)/76))
	}

	// ADS-B emitter categories provide a rough fallback, not dimensions.
	switch strings.ToUpper(strings.TrimSpace(category)) {
	case "A1": // light
		return 0.65
	case "A2": // small
		return 0.8
	case "A4": // high vortex (e.g. 757)
		return 1.15
	case "A5": // heavy
		return 1.4
	case "A7": // rotorcraft
		return 0.7
	default: // large (A3) or unknown
		return 1
	}
}

// FAA Aircraft Characteristics Database, October 2024.
// https://www.faa.gov/airports/engineering/aircraft_char_database
// ACD_Data: ICAO_Code (A) → max(wingspans and length in feet, P:R)
// multiplied by 0.3048 and rounded to the nearest metre.
var aircraftSizeMetres = map[string]int{
	"A10": 18, "A124": 73, "A19N": 36, "A20N": 38, "A21N": 45, "A306": 54, "A30B": 53, "A310": 47,
	"A318": 34, "A319": 36, "A320": 38, "A321": 45, "A332": 60, "A333": 64, "A337": 63, "A338": 64,
	"A339": 64, "A342": 60, "A343": 64, "A345": 68, "A346": 75, "A359": 67, "A35K": 74, "A388": 80,
	"A400": 45, "A5": 11, "AA1": 7, "AA5": 10, "AC11": 10, "AC50": 15, "AC56": 15, "AC68": 15,
	"AC6L": 13, "AC80": 14, "AC90": 16, "AC95": 16, "AEST": 11, "AN12": 38, "AN72": 32, "AR11": 11,
	"ASTR": 17, "AT3T": 16, "AT43": 25, "AT44": 25, "AT45": 25, "AT46": 25, "AT5T": 16, "AT6T": 17,
	"AT72": 27, "AT73": 27, "AT75": 27, "AT76": 27, "AT8T": 18, "B18T": 14, "B190": 18, "B2": 52,
	"B350": 18, "B36T": 10, "B37M": 36, "B38M": 40, "B39M": 42, "B461": 26, "B462": 29, "B52": 56,
	"B703": 47, "B712": 38, "B721": 41, "B722": 47, "B732": 31, "B733": 33, "B734": 36, "B735": 31,
	"B736": 36, "B737": 36, "B738": 39, "B739": 42, "B741": 71, "B742": 71, "B743": 71, "B744": 71,
	"B748": 76, "B752": 47, "B753": 54, "B762": 49, "B763": 55, "B764": 61, "B772": 64, "B773": 64,
	"B778": 72, "B779": 77, "B77L": 65, "B77W": 74, "B788": 60, "B789": 63, "B78X": 68, "BA11": 28,
	"BCS1": 35, "BCS3": 39, "BE10": 14, "BE18": 15, "BE19": 10, "BE20": 17, "BE23": 10, "BE24": 10,
	"BE30": 18, "BE33": 10, "BE35": 11, "BE36": 10, "BE40": 15, "BE50": 14, "BE55": 12, "BE58": 12,
	"BE60": 12, "BE65": 14, "BE70": 15, "BE76": 12, "BE77": 9, "BE80": 15, "BE95": 12, "BE99": 14,
	"BE9L": 15, "BE9T": 17, "BL17": 10, "BL8": 11, "BLCF": 72, "BT36": 12, "C120": 10, "C130": 40,
	"C140": 10, "C150": 10, "C152": 10, "C160": 40, "C162": 9, "C17": 53, "C170": 11, "C172": 11,
	"C175": 11, "C177": 11, "C180": 11, "C182": 11, "C185": 11, "C188": 13, "C195": 11, "C206": 11,
	"C207": 11, "C208": 16, "C210": 11, "C212": 19, "C240": 11, "C25A": 15, "C25B": 16, "C25C": 16,
	"C25M": 14, "C303": 12, "C30J": 40, "C310": 11, "C320": 11, "C335": 12, "C340": 13, "C402": 13,
	"C404": 14, "C414": 13, "C421": 13, "C425": 13, "C441": 15, "C500": 14, "C501": 14, "C510": 13,
	"C525": 14, "C526": 14, "C550": 16, "C551": 16, "C55B": 16, "C560": 16, "C56X": 17, "C650": 17,
	"C680": 19, "C68A": 22, "C700": 22, "C72R": 11, "C750": 22, "C77R": 11, "C82R": 11, "CH7A": 10,
	"CH7B": 10, "CL30": 21, "CL35": 21, "CL41": 11, "CL60": 21, "CN35": 26, "COL3": 11, "COL4": 11,
	"COUR": 12, "CRJ1": 27, "CRJ2": 27, "CRJ7": 32, "CRJ9": 36, "CRUZ": 9, "CVLP": 28, "CVLT": 32,
	"D328": 21, "DA40": 12, "DA42": 14, "DC10": 55, "DC3": 29, "DC3S": 27, "DC3T": 29, "DC6": 36,
	"DC87": 57, "DC91": 32, "DC93": 36, "DC95": 41, "DH8A": 26, "DH8B": 26, "DH8C": 27, "DH8D": 33,
	"DHC2": 15, "DHC6": 20, "DHC7": 28, "DV20": 11, "E110": 15, "E120": 20, "E135": 28, "E145": 30,
	"E170": 30, "E190": 36, "E195": 39, "E290": 36, "E295": 42, "E35L": 26, "E45X": 30, "E50P": 13,
	"E545": 20, "E550": 21, "E55P": 16, "E75L": 32, "E75S": 32, "EA50": 11, "ERCO": 9, "EVOT": 11,
	"F15": 19, "F16": 15, "F18H": 17, "F18S": 18, "F22": 19, "F2TH": 20, "F406": 15, "F900": 20,
	"FA10": 14, "FA20": 17, "FA50": 19, "FA7X": 26, "FA8X": 26, "FDCT": 9, "G150": 17, "G164": 13,
	"G280": 20, "GA5C": 28, "GA6C": 29, "GA7": 11, "GALX": 19, "GC1": 9, "GL5T": 30, "GL7T": 34,
	"GLEX": 30, "GLF2": 24, "GLF3": 25, "GLF4": 27, "GLF5": 29, "GLF6": 30, "H25A": 15, "H25B": 16,
	"H25C": 16, "HA4T": 21, "HAWK": 11, "HDJT": 13, "HUSK": 11, "IL76": 51, "J328": 21, "JS31": 16,
	"JS32": 16, "JS41": 19, "K35R": 42, "KODI": 14, "L29B": 18, "L5": 10, "L8": 11, "LA4": 12,
	"LJ23": 13, "LJ24": 13, "LJ25": 15, "LJ31": 15, "LJ35": 15, "LJ40": 17, "LJ45": 18, "LJ55": 17,
	"LJ60": 18, "LJ70": 17, "LJ75": 18, "LNC4": 10, "LNP4": 10, "M20P": 11, "M20T": 11, "M5": 9,
	"MD11": 62, "MD81": 45, "MD82": 45, "MD83": 45, "MD87": 40, "MD88": 45, "MD90": 47, "MU2": 12,
	"MU30": 15, "NAVI": 10, "P180": 14, "P210": 12, "P28A": 11, "P28B": 11, "P28R": 11, "P28T": 11,
	"P3": 35, "P32R": 11, "P32T": 11, "P46T": 13, "P51": 11, "P68": 12, "P750": 13, "P8": 39,
	"PA11": 11, "PA12": 11, "PA16": 9, "PA18": 11, "PA20": 9, "PA22": 9, "PA23": 11, "PA24": 11,
	"PA25": 11, "PA27": 11, "PA30": 11, "PA31": 12, "PA32": 11, "PA34": 12, "PA36": 12, "PA38": 10,
	"PA44": 12, "PA46": 13, "PAT4": 13, "PAY1": 13, "PAY2": 13, "PAY3": 15, "PAY4": 15, "PC12": 16,
	"PC24": 17, "PRM1": 14, "R721": 41, "R722": 47, "RJ1H": 31, "RJ85": 29, "RV12": 8, "S108": 10,
	"S22T": 12, "SB20": 27, "SBR1": 14, "SBR2": 14, "SC7": 20, "SF34": 23, "SF50": 12, "SH33": 23,
	"SH36": 23, "SR20": 12, "SR22": 12, "SU95": 30, "SW3": 14, "SW4": 18, "T210": 12, "T28": 12,
	"T34P": 10, "T38": 14, "T6": 13, "TAYB": 11, "TB20": 10, "TBM7": 13, "TBM8": 13, "TBM9": 13,
	"TEX2": 10, "TOBA": 10, "V22": 19, "WW24": 16,
}
