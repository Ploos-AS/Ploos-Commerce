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
	Name, Number, Address, Register, TradingName, Website, Support string
}

func company(settings SiteSettings) companyInformation {
	return companyInformation{CompanyName, CompanyNumber, CompanyAddress, CompanyRegister, "Ploos Commerce", settings.CompanyWebsite, settings.Support}
}
