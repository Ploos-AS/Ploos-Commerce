package portal

// Store is a Ploos Commerce brand. URLs and seller details are supplied per storefront.
type Store struct {
	Slug, Name, Group, Description                              string
	ShopURL, FeedURL, Seller, TermsURL                          string
	BrandDomain, Category, LogoURL                              string
	ShippingURL, ReturnsURL, SupportURL                         string
	Provider, Market, Language, Currency, VerificationReference string
	Enabled                                                     bool
}

var registry = []Store{
	{Slug: "backswing", BrandDomain: "backswing.no", Category: "Golf", Name: "BackSwing", Group: "Sport & outdoors", Description: "Golf apparel and humor for life on and off the course."},
	{Slug: "freshteez", BrandDomain: "freshteez.no", Category: "Fashion, typography and lifestyle", Name: "FreshTeez", Group: "Art & humor", Description: "Creative apparel built around original designs."},
	{Slug: "divesite", BrandDomain: "divesite.no", Category: "Scuba diving", Name: "DiveSite", Group: "Sport & outdoors", Description: "Merchandise inspired by scuba diving and underwater life."},
	{Slug: "hackshop", BrandDomain: "hackshop.no", Category: "Technology and computing", Name: "HackShop", Group: "Tech & imagination", Description: "Computing, programming, hacking culture and retrocomputing."},
	{Slug: "cacotopia", BrandDomain: "cacotopia.no", Category: "Science fiction, dystopian and futuristic designs", Name: "Cacotopia", Group: "Tech & imagination", Description: "Science fiction, dystopian worlds and futuristic designs."},
	{Slug: "cattees", BrandDomain: "cattees.no", Category: "Cats", Name: "CatTees", Group: "Animals & prehistory", Description: "Cat-themed merchandise for people who love cats."},
	{Slug: "dogtees", BrandDomain: "dogtees.no", Category: "Dogs", Name: "DogTees", Group: "Animals & prehistory", Description: "Dog-themed merchandise for people who love dogs."},
	{Slug: "dinotees", BrandDomain: "dinotees.no", Category: "Dinosaurs", Name: "DinoTees", Group: "Animals & prehistory", Description: "Dinosaur-themed merchandise inspired by prehistoric life."},
	{Slug: "funshirt", BrandDomain: "funshirt.no", Category: "Humor", Name: "FunShirt", Group: "Art & humor", Description: "Norwegian humor and typography."},
}

var collectionNames = []string{"Sport & outdoors", "Art & humor", "Tech & imagination", "Animals & prehistory"}
