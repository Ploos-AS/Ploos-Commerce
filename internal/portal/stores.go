package portal

// Store is a Ploos Commerce brand. URLs and seller details are supplied per storefront.
type Store struct {
	Slug, Name, Group, Description     string
	ShopURL, FeedURL, Seller, TermsURL string
}

var registry = []Store{
	{Slug: "backswing", Name: "BackSwing", Group: "Sport & outdoors", Description: "Golf apparel and humor for life on and off the course."},
	{Slug: "freshteez", Name: "FreshTeez", Group: "Art & humor", Description: "Creative apparel built around original designs."},
	{Slug: "divesite", Name: "DiveSite", Group: "Sport & outdoors", Description: "Merchandise inspired by scuba diving and underwater life."},
	{Slug: "hackshop", Name: "HackShop", Group: "Tech & imagination", Description: "Computing, programming, hacking culture and retrocomputing."},
	{Slug: "cacotopia", Name: "Cacotopia", Group: "Tech & imagination", Description: "Science fiction, dystopian worlds and futuristic designs."},
	{Slug: "cattees", Name: "CatTees", Group: "Animals & prehistory", Description: "Cat-themed merchandise for people who love cats."},
	{Slug: "dogtees", Name: "DogTees", Group: "Animals & prehistory", Description: "Dog-themed merchandise for people who love dogs."},
	{Slug: "dinotees", Name: "DinoTees", Group: "Animals & prehistory", Description: "Dinosaur-themed merchandise inspired by prehistoric life."},
	{Slug: "funshirt", Name: "FunShirt", Group: "Art & humor", Description: "Norwegian humor and typography."},
}

var collectionNames = []string{"Sport & outdoors", "Art & humor", "Tech & imagination", "Animals & prehistory"}
