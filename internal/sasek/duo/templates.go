package duo

// Lines alternate and the pineapple is always last, so only texts are listed.
// {fact} is filled from the decision's facts.
var templates = map[string][][]string{
	// facts: jobs, minutes
	"prepnuti-modelu": {
		{"Přepni to hned, ať nečekáme!", "Přepnutí přeruší: {jobs}. Nespěchá-li to, počkej."},
		{"Ta druhá úloha to přežije, ne?", "Možná začne znovu: {jobs}. Model pak dostaneš na {minutes} minut."},
		{"Co se může stát?", "Zastaví se {jobs}. Když počkáš, odpověď přijde sama."},
	},
	// facts: recipient
	"neznamy-prijemce": {
		{"Adresa vypadá dobře, pošli to!", "{recipient} mezi známými nemáš. Zkontroluj adresu, zpátky to nevezmeš."},
		{"Kdo to vlastně je?", "Nevím, {recipient} vidím poprvé. Ověř ho, než odešleš."},
		{"Jeden mail nikoho nezabije.", "Špatnému příjemci pošleš celý text. {recipient} je nový."},
	},
	// facts: sender, reason
	"podezrely-odesilatel": {
		{"Píšou, že to hoří! Klikneme?", "Ne. {sender}: {reason}. Na odkaz neklikej."},
		{"Logo sedí, tak je to pravé, ne?", "Logo zkopíruje každý. {sender}: {reason}."},
		{"Co když o účet přijdeme?", "Přihlas se napřímo, ne z mailu. {sender}: {reason}."},
	},
	// facts: grant, date
	"koncici-grant": {
		{"Prodluž to navždy a je klid!", "Navždy ne. Grant {grant} končí {date}. Používáš-li ho, prodluž ho v trezoru."},
		{"Co se stane, když to necháme být?", "Od {date} grant {grant} neplatí a já se zeptám, nebo odmítnu."},
		{"To přece nikdo nehlídá.", "Hlídám já. Grant {grant} platí do {date}."},
	},
	// facts: count, grant
	"povolit-vzdy": {
		{"Schvaluješ to pořád dokola, povol všechno!", "Všechno ne. Jen tohle: {grant}."},
		{"Nebaví tě klikat?", "Stejnou věc jsi schválil už {count}×. Můžu ji dělat sám, v mezích: {grant}."},
		{"Tak ať se už neptá!", "Dá se to zúžit: {grant}. Vypneš to kdykoli."},
	},
	// facts: app, reason
	"zamitnuti-obchod": {
		{"Pošli to znovu, třeba si nevšimnou!", "Všimnou. {app}: {reason}. Nejdřív oprava."},
		{"Tak se odvoláme!", "Odvolání má smysl, jen když se pletou. {app}: {reason}."},
		{"Co teď?", "Přečti důvod, oprav, pošli. {app}: {reason}."},
	},
	// facts: repo, job
	"cervene-ci": {
		{"U mě to funguje, mergni to!", "{repo}: padá {job}. Červené se nemerguje."},
		{"Pustíme to ještě jednou?", "Jednou klidně. Spadne-li {job} v {repo} znovu, je to chyba."},
		{"Smažeme ten test a hotovo!", "Pak nevíš, co je rozbité. {repo}: padá {job}."},
	},
	// facts: job, reason
	"nocni-uloha": {
		{"Pustíme ji znovu a uvidíme!", "{job} spadla: {reason}. Bez opravy spadne zas."},
		{"Nikdo si toho nevšimne.", "Všimneš si ráno. {job}: {reason}."},
		{"Je to vážné?", "Výsledek chybí. {job}: {reason}."},
	},
}
