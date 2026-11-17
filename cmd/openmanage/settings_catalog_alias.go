package main

import "github.com/NishantJh/OpenManage/cmd/openmanage/settingscatalog"

// Names the server code already uses for the catalog's types and builders.
type (
	settingKind  = settingscatalog.Kind
	riskClass    = settingscatalog.Risk
	settingField = settingscatalog.Field
	settingsPage = settingscatalog.Page
)

const (
	kindString     = settingscatalog.KindString
	kindEnum       = settingscatalog.KindEnum
	kindBool       = settingscatalog.KindBool
	kindInt        = settingscatalog.KindInt
	kindHostname   = settingscatalog.KindHostname
	kindIPv4       = settingscatalog.KindIPv4
	kindList       = settingscatalog.KindList
	kindSecret     = settingscatalog.KindSecret
	riskSafe       = settingscatalog.RiskSafe
	riskDisruptive = settingscatalog.RiskDisruptive
	riskManagement = settingscatalog.RiskManagement
)

var (
	settingsPages         = settingscatalog.Pages
	sharedSettingKeys     = settingscatalog.SharedSettingKeys
	countryCodes          = settingscatalog.CountryCodes
	validLeaseTime        = settingscatalog.ValidLeaseTime
	validDNSOption        = settingscatalog.ValidDNSOption
	validNTPServer        = settingscatalog.ValidNTPServer
	naturalLess           = settingscatalog.NaturalLess
	uciBoolValue          = settingscatalog.UCIBool
	wirelessField         = settingscatalog.WirelessField
	dhcpField             = settingscatalog.DHCPField
	networkInterfaceField = settingscatalog.NetworkInterfaceField
	asChoice              = settingscatalog.AsChoice
	intPtr                = func(v int) *int { return &v }
)

var (
	wirelessKeyPattern    = settingscatalog.WirelessKeyPattern
	mobilityDomainPattern = settingscatalog.MobilityDomainPattern
)
