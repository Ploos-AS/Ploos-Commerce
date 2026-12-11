package portal

// Company identity follows the public Brønnøysund register record.
const (
	ProductionOrigin = "https://commerce.ploos.no"
	CompanyName      = "Ploos AS"
	CompanyNumber    = "931 173 723"
	CompanyAddress   = "Nedre Høgåsen 2, 4440 Tonstad, Norway"
	CompanyWebsite   = "https://www.ploos.no/"
	CompanyRegister  = "https://virksomhet.brreg.no/en/oppslag/enheter/931173723"
)

type companyInformation struct {
	Name, Number, Address, Register, TradingName, Website, Support, Country, Legal, Privacy string
}

func company(settings SiteSettings) companyInformation {
	register := ""
	if settings.Number == CompanyNumber {
		register = CompanyRegister
	}
	return companyInformation{
		Name: settings.LegalName, Number: settings.Number, Address: settings.Address, Register: register,
		TradingName: settings.TradingName, Website: settings.CompanyWebsite, Support: settings.Support,
		Country: settings.Country, Legal: settings.LegalInformation, Privacy: settings.PrivacyInformation,
	}
}
