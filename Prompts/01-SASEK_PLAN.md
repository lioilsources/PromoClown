# 01-SASEK_PLAN.md: Šašek, osobní agent nad PromoClownem

> **Pro:** Opus v Claude Code, repo `lioilsources/PromoClown`, umístění `Prompts/01-SASEK_PLAN.md`.
> **Typ:** přírůstek k `00-OPENCLAW_PROMO_PLAN.md`. Ten soubor se nemění a promo tok běží dál beze změny.
> **Stav podkladů:** PromoClown `d7e4f2d` (29. 12. 2026), AiStack `5470b9f`, SecOps `8380dff`, Avatar `5903495`, UGCFactory `f7a0c64`, PromoHub `17857de`, StoreMetrics `81b6e29`, Distribution `8dd7821`.
> **Veřejné repo:** žádné IP, e-maily, domovské cesty ani ID. Konkrétní hodnoty patří do privátního repa `SasekTrezor` (kap. 5).
> **Značky:** **R** = rozhodnutí, **OVĚŘ** = ověř před stavbou, **OLIN** = ruční krok vlastníka.
>
> „Šašek“ je pracovní jméno: dvorní šašek smí králi říct pravdu a z klauna je to krok.
>
> **Revize 2 (30. 12. 2026):** zapracované odpovědi Olina (kap. 16), nová postava a porada dvojice Ananas a Banán (kap. 11.1 a 12).

---

## 1. Co stavíme

Osobní agent ve stylu Muse od Mety, na vlastním železe, ovládaný z jednoho chatu v Telegramu.

1. **Jeden chat.** Píšeš volně česky. Schválení, brief i výsledky chodí tamtéž.
2. **Přístupy deklarativně.** Co smí, je v YAML v gitu. Ptá se jen na to, co YAML nepokrývá.
3. **Ruce.** Pošta (číst, posílat), web (klikat), App Store Connect na M2, IFTTT, promo, obchody, stroje.
4. **Denní brief** v pevný čas, i když model zrovna neběží.
5. **Tvář.** Šašek je chibi 3D ananas s rolničkami a tváří nalíčenou na šaška. Grimasa ukazuje, co právě dělá.
6. **Porada dvojice.** U těžších rozhodnutí se Ananas krátce pohádá s hloupým Banánem a ty jen klikneš.

**Není cílem (v1):** platby a nákupy, víc uživatelů, náhrada Director session, úpravy kódu v repech, hlasové hovory.

### Muse a naše obdoba

| Muse | Šašek |
|---|---|
| vlastní VM s prohlížečem v cloudu Mety | JODA (stav, pravidla, trezor) + SPARK (model) + M2 a oddělený prohlížeč (ruce) |
| Sentinel schvaluje vše, co jde ven | deterministická brána v Go na JODĚ, bez LLM |
| agent nevidí hesla ani tokeny | trezor na JODĚ, model dostane jen výsledek |
| WhatsApp, Messenger, vlastní appka | Telegram, později Mini App |
| ptá se před e-mailem a nákupem | režimy `ask` / `delay` / `notify` / `auto`, nákupy vůbec |
| přehled, co udělal a co chystá | tabulka `actions`, `/log`, sekce v briefu |

### Poučení z průlomu do Muse (NebuSec, 20. 11. 2026)

Jedna útočníkova stránka stačila k ovládnutí uživatelova stroje v cloudu: chyba v Chromiu při exportu do PDF, pak díra v jádru. Hlídač i úložiště hesel ležely na stejném stroji jako agent. Z toho plynou tři pravidla, která platí v celém plánu:

- **Brána a trezor nikdy na stroji, kde běží model nebo prohlížeč.**
- **Prohlížeč, který čte cizí web, nemá žádné přihlášení ani data.**
- **Převod dokumentů (PDF, obrázky, přílohy) je spouštění cizího kódu.** Běží v jednorázovém kontejneru bez tajemství.

---

## 2. Výchozí stav: co už máš a co z toho plyne

| Fakt | Odkud | Důsledek |
|---|---|---|
| Agent token nemůže schválit ani publikovat, schválení je vázané na revizi, vše ověřené testem | SecOps `promoclown-*` | Tenhle vzor zobecníme z postů na libovolnou akci. |
| Approval bot je na JODĚ, bez LLM, s vlastním tokenem | `internal/approvals` | Stane se z něj hlavní chat (R3). |
| Model `qwen36` běží jen v profilu `llm`. Digest se ve frontě brokeru zdržel i o den dva. | `promo-daily-digest.service`, spark-broker | Chat ani brief nesmí na modelu záviset (R7). |
| `openclaw-default` záměrně nemá fallback, jiný model by rozbil tool calling | `litellm_config.yaml` | Model podle profilu vybírá worker, ne LiteLLM. |
| Odolnost proti injection v benchi C4: Gemma-4 100 %, Nano 80 %, **qwen36 60 %**, **director 20 %** | AiStack `PLAN-model-bench.md` §6a | Model není bezpečnostní hranice. Hranicí je brána (kap. 6). |
| Agentní scénáře C1: Gemma-4 92/100 %, director 83/80 %, **qwen36 50/50 %** (ale 20 s na scénář) | tamtéž | Úzké nástroje, hotové recepty a pravidla v kódu. Nečekej volnou autonomii na úrovni Muse. |
| IFTTT dovnitř i ven umí PromoHub, neznámé eventy jen zapisuje | PromoHub `internal/hub` | Nový veřejný endpoint netřeba, Šašek čte jeho eventy. |
| Většinu práce v ASC umí API a `distctl`; prohlížeč zbývá na založení appky a App Privacy | DevConventions `rucni-kroky.md` | Nejdřív API, prohlížeč až potom (R9). |
| Přihlášení a 2FA do ASC dělá Olin | tamtéž | Zůstává. Agent hlídá relaci a ozve se, když vyprší (R10). |
| M2 nemá paměť nazbyt | DevConventions | Chrome jen na vyžádání, po 10 min nečinnosti zavřít. |
| Avatar Studio dělá 2D portréty a postavy. Chibi preset ani 3D nemá. | Avatar `README.md`, `data/presets` | Vznikne skrytý preset bez tváře pro ovocné postavy. Kostru pro lidi z UGCFactory nepotřebují (kap. 12). |

---

## 3. Rozhodnutí

| # | Rozhodnutí |
|---|---|
| **R1** | Základ je PromoClown. OpenClaw zůstává mozkem, Go kód na JODĚ bránou. Nová logika do `internal/sasek/*`, vlastní databáze `sasek.db`. Tabulky postů se nemění. |
| **R2** | JODA je recepce a brána, SPARK mozek, M2 a venkovní prohlížeč ruce. Mozek i ruce si práci **tahají** z JODY, nikdo nevolá na ně. |
| **R3** | Jeden chat = dnešní approval bot, jen přejmenovaný v BotFatheru. Současné schvalování postů tak funguje dál bez migrace. Kanál Telegram v OpenClaw se vypne. Token agentního bota zůstává jen na odesílání (broker, `extprobe`). |
| **R4** | Tajemství jsou zašifrovaná (SOPS + age) v privátním repu. Dešifruje je jediný proces `sasek-exec` na JODĚ. Bitwarden zůstává pro lidi, agent do něj přístup nemá. |
| **R5** | Co není výslovně povolené, je zakázané. Každý grant má režim, limit a platnost. |
| **R6** | Kdo četl cizí obsah, je „ušpiněný“ a akce ven se zpřísní na dotaz (kap. 6.3). |
| **R7** | Model běží lokálně podle profilu brokeru. Bez modelu fungují příkazy, schvalování, brief, triggery a recepty. Cloud je vypnutý. Když model neběží, karta nabídne [Přepni teď]. |
| **R8** | Dva oddělené prohlížeče: přihlášený (M2) a venkovní (jednorázový, bez přihlášení). |
| **R9** | Pořadí cest: API → CLI (`distctl`, `sparkctl`) → recept v prohlížeči → volné klikání. |
| **R10** | Heslo k Apple ID a 2FA zadává Olin. Agent ho nikdy nemá, ani v trezoru. |
| **R11** | Tvrdé zákazy jsou v kódu a YAML je neodemkne (kap. 6.5). |
| **R12** | Veřejné posty zůstávají na schválení, jak platí v PromoClownovi. Změna je jeden řádek v grantech a je na Olinovi. |
| **R13** | **Každý odchozí e-mail schvaluje Olin**, i známým a i odpovědi. Strop `ask` pro `mail.send` je v kódu, grant ho nezvedne a [Povolit vždy…] se u mailu nenabízí. |
| **R14** | Rozhodnutí je záznam s možnostmi, dopady a doporučením. Dialog Ananase a Banána je jen jeho podání, tlačítka a fakta tvoří kód (kap. 11.1). |

---

## 4. Architektura

```
                       Telegram (jeden chat)
                              │ long polling
 JODA ────────────────────────┼─────────────────────────────────────────
   promo-api                  ▼
     internal/approvals    chat, příkazy, karty ke schválení (bez LLM)
     internal/sasek
       policy              granty → režim (deny/ask/delay/notify/auto)
       turns               fronta myšlení pro mozek
       actions             fronta akcí, revize, audit
       brief, triggers     pevný čas, cron, IFTTT, hlídače
          │ permit (HMAC, hash obsahu)
          ▼ jen vnitřní síť compose
   sasek-exec              jediný, kdo má klíč k trezoru
     mail · ifttt · github · asc-api · proxy pro prohlížeče
 ────▲──────────────▲──────────────────────────────▲────────────────────
     │ claim        │ claim                        │ claim
 SPARK              M2 (vlastní macOS účet)        venkovní prohlížeč
   sasek-brain        webhand, profil `asc`          jednorázový kontejner
   OpenClaw → LLM     přihlášené weby                cizí web, PDF, přílohy
   CLI `sasek`        jen povolené domény            žádná tajemství
```

### Komponenty

| Binárka | Kde | Role | Co nesmí mít |
|---|---|---|---|
| `promo-api` (rozšířená) | JODA | chat, pravidla, fronty, brief | klíč k trezoru |
| `sasek-exec` (nová) | JODA, vlastní kontejner bez publikovaného portu | vykoná schválenou akci | LLM, port na LAN |
| `sasek-brain` (nová) | SPARK, user systemd | vezme turn, zavolá OpenClaw, vrátí text | Telegram token, přístupy |
| `sasek` CLI (nová) | SPARK, allowlist OpenClaw | jediný nástroj modelu | víc než token `brain` |
| `webhand` (nová) | M2 a venkovní prohlížeč | klikání podle úzkého API | syrové CDP směrem k modelu |

Nové tokeny, každý jiný, aspoň 32 znaků, kontrola při startu jako dnes: `SASEK_BRAIN_TOKEN`, `SASEK_HAND_M2_TOKEN`, `SASEK_HAND_OPEN_TOKEN`, `SASEK_PERMIT_KEY`.

### Cesta jedné zprávy

1. Napíšeš „odpověz Petrovi, že v úterý můžu“.
2. Bot zkusí deterministický příkaz. Není to on, založí `turn` a hned odpoví stavem (👀, nebo kdy bude model).
3. `sasek-brain` si turn vezme a pustí `openclaw agent --session-id … --model … --message-file - --json`.
4. Model volá `sasek mail thread …` a `sasek mail reply …`. Brána každé volání posoudí.
5. E-mail má strop `ask`: v chatu se objeví karta s příjemcem a celým textem a tlačítky **[Odeslat] [Upravit] [Zahodit]**.
6. Po klepnutí `sasek-exec` ověří permit a hash textu, odešle a zapíše výsledek.

---

## 5. Trezor: přístupy deklarativně

Privátní repo `lioilsources/SasekTrezor`, na JODĚ jako pracovní kopie.

```
accounts.yaml        účty a weby: co existuje a kudy se tam chodí
grants.yaml          co smí agent
grants.d/            granty vzniklé tlačítkem „Povolit vždy“
contacts.yaml        známí příjemci (u neznámého karta varuje)
triggers.yaml        když X, udělej Y
brief.yaml           sekce a časy
recipes/*.yaml       naučené postupy v prohlížeči
secrets.sops.yaml    zašifrované hodnoty (jména klíčů čitelná, hodnoty ne)
```

- Privátní age klíč leží jen na JODĚ (0600, uid `sasek-exec`), záloha v Bitwardenu.
- `sasekctl secret set <jméno>` čte hodnotu ze stdin a nikdy ji nevypíše. `sasekctl check` validuje schéma, odkazy a platnosti.
- Nasazení: `sasekctl deploy` → kontrola → atomická výměna → **bot pošle rozdíl v grantech do chatu**. Rozbitý soubor se nenasadí a platí předchozí.
- Agent trezor nečte ani nemění. Umí jen navrhnout grant (kap. 6.4).

### 5.1 `accounts.yaml`

```yaml
version: 1
accounts:
  mail-osobni:
    kind: imap
    secret: mail_osobni            # odkaz do secrets.sops.yaml
    sensitivity: normal
  mail-firma:
    kind: imap
    secret: mail_firma
    sensitivity: normal
  asc:
    kind: browser
    hand: m2
    profile: asc
    origins: ["https://appstoreconnect.apple.com"]
    login: human                   # heslo a 2FA zadává Olin, agent jen hlásí vypršení
    default_access: read           # zápisové požadavky blokuje síťová vrstva
  ifttt:
    kind: ifttt
    secret: ifttt_key
    events: [sasek_svetla, sasek_poznamka]
  venkovni-web:
    kind: browser
    hand: open
    profile: ephemeral             # po každém úkolu se zahodí
```

### 5.2 `grants.yaml`

```yaml
version: 1
defaults: {mode: deny}
limits: {outward_per_day: 30}

grants:
  - id: posta-cteni
    tool: mail.read
    accounts: [mail-osobni, mail-firma]
    mode: auto

  - id: posta-odeslani
    tool: mail.send                # nový mail i odpověď
    accounts: [mail-osobni, mail-firma]
    mode: ask                      # R13, strop v kódu

  - id: web-cteni
    tool: web.read
    accounts: [venkovni-web]
    mode: auto
    limit: 200/day

  - id: asc-cteni
    tool: web.read
    accounts: [asc]
    mode: auto

  - id: asc-recepty
    tool: recipe.run
    accounts: [asc]
    when: {recipe: [asc-nova-appka, asc-app-privacy]}
    mode: ask
    expires: 2027-06-30

  - id: ifttt-ven
    tool: ifttt.fire
    accounts: [ifttt]
    mode: notify
    limit: 20/day
    expires: 2027-06-30

  - id: promo-navrh
    tool: promo.draft
    mode: auto

  - id: promo-publikace
    tool: promo.publish
    mode: ask                      # R12

  - id: spark-okno
    tool: spark.window
    mode: ask
```

### 5.3 Režimy

| Režim | Co se stane | Kdy ho dát |
|---|---|---|
| `deny` | odmítne a řekne proč | výchozí |
| `ask` | karta, čeká na tlačítko, po 24 h propadne | cizí příjemce, veřejný obsah, zápis do obchodu |
| `delay` | karta s hotovým obsahem, po lhůtě se provede samo | vratné akce; staví se až ve F6, první verze ho nepotřebuje |
| `notify` | provede hned a napíše | drobnosti |
| `auto` | provede potichu, je v `/log` a v briefu | čtení, návrhy, poznámky |

---

## 6. Brána

### 6.1 Třídy nástrojů

| Třída | Příklady | Výchozí strop |
|---|---|---|
| **R** vlastní data | metriky, stav brokeru, kalendář, posty | `auto` |
| **X** cizí obsah | tělo e-mailu, web, recenze, zmínky, payload webhooku | `auto`, ušpiní turn |
| **W** vnitřní zápis | návrh postu, připomínka, poznámka do paměti | `auto` |
| **O** akce ven | e-mail, IFTTT, zápis v ASC, publikace | podle grantu |
| **H** tvrdý zákaz | kap. 6.5 | nejde povolit |

### 6.2 Akce: jeden životní cyklus pro všechno

`proposed → waiting | delayed → approved → running → done | failed | unknown`, dále `rejected`, `cancelled`, `expired`.

- **Revize a hash.** Úprava zvýší `revision`. Tlačítko nese ID a revizi. `sasek-exec` dostane permit `{action_id, revision, payload_sha256, grant_id, exp}` podepsaný HMAC a hash si přepočítá. Nesedí-li, odmítne.
- **`unknown`** je stav, kdy proces spadl uprostřed. Odeslání e-mailu se nikdy neopakuje samo, zeptá se.
- **Limity** (na grant, na den celkem) počítá brána, ne model.

### 6.3 Ušpiněný turn

Rizikové je spojení tří věcí: soukromá data, cizí text a možnost poslat něco ven. Brána proto sleduje, co turn viděl.

1. Cizí obsah čte **čtenář**: samostatné volání modelu bez nástrojů, jeden mail nebo stránka na jedno volání, výstup jen JSON podle schématu (kdo, co chce, termín, shrnutí do 300 znaků). Hlavní konverzace dostane jen tenhle JSON.
2. I tak je turn a jeho relace označená `tainted`. Akce třídy O pak spadnou na `ask`, bez ohledu na grant.
3. Výjimky ve v1 nejsou. Validátor grant s klíčem `tainted` odmítne.
4. Čistý list: `/cisto`, nebo 6 h bez zprávy.
5. Poznámka do paměti z ušpiněného turnu čeká na potvrzení. Jinak by cizí mail mohl agentovi podstrčit trvalou „vzpomínku“.

### 6.4 Jak se přestane ptát

- Pod kartou `ask` je **[Povolit vždy…]**, kromě e-mailů (R13). Bot nabídne konkrétní grant (nástroj, účet, příjemce, limit, platnost 90 dní) a zapíše ho deterministický kód, ne model.
- Když pětkrát za 30 dní schválíš akci stejného tvaru beze změny, bot grant nabídne sám.
- Brief 7 dní předem připomene končící granty: **[Prodloužit o 90 dní] [Nechat vypršet]**.
- Metrika úspěchu: počet dotazů denně. Cíl po měsíci je nejvýš 3 mimo promo posty a e-maily.

### 6.5 Tvrdé zákazy (konstanta v kódu, test na každý bod)

Platby, nákupy, předplatné, převody · heslo, 2FA, obnova nebo zabezpečení jakéhokoli účtu · smlouvy, daně a banka v obchodech · smazání appky, účtu, repa, schránky, zálohy · změna grantů, trezoru a vlastní konfigurace · spouštění staženého souboru · hromadné rozesílání (víc než 5 příjemců najednou).

### 6.6 Chat jako útočná plocha

- Text modelu jde funkcí `SendAgentText`, která **neumí tlačítka**. Karty tvoří jen kód a mají pevnou hlavičku. Model tak nemůže kartu napodobit.
- Náhledy odkazů zůstávají vypnuté jako dnes. Adresa s daty v parametru by jinak při načtení náhledu unikla.
- HTML z modelu se escapuje, odkaz se ukazuje celý, ne schovaný pod textem.
- **OLIN:** na Telegramu zapnout dvoufázové ověření. Kdo má tvou relaci, má agenta.
- Zprávy s botem nejsou koncově šifrované. Účet se `sensitivity: high` se proto v chatu objeví jen jako „3 zprávy z banky“, bez obsahu.

---

## 7. Mozek a dostupnost modelu

### 7.1 Který model kdy

Worker se zeptá brokeru na profil a alias zvolí výslovně:

| Profil | Alias | Co smí |
|---|---|---|
| `llm` | `openclaw-default` (qwen36) | chat s nástroji, výchozí stav |
| `gemma` | alias Gemmy-4 | totéž, spolehlivější, ale pomalé |
| `director` | `swarm-director` | odpovědi a čtecí nástroje; akce třídy O vždy `ask` (C4 = 20 %) |
| `gptoss` | `lab` | jen text, dokud neprojde benchem z F0 |
| `comfy` | žádný velký LLM | bez modelu, viz níže |

**OVĚŘ:** tool calling directora v profilu, který broker opravdu spouští (0,75), a jestli Gemma v brokeru běží s nástroji.

### 7.2 Když model není

Bot odpoví hned: „Model teď nejede, běží comfy (Kirian, odhad do 14:30).“ a nabídne:

- **[Počkám]** turn zůstane ve frontě, odpověď přijde sama.
- **[Přepni teď]** `sparkctl window qwen36 20m` s doslovnou citací tvé zprávy. Je to tvoje kliknutí, takže pravidlo brokeru o okně jménem uživatele platí. Karta předem ukáže, co se přeruší.

Bez modelu dál běží: `/brief`, `/stav`, `/log`, `/granty`, schvalování, triggery, recepty, hlídače, připomínky.

### 7.3 OpenClaw

- Nový agent `sasek` s vlastním workspace (`workspace-sasek/`), promo agent zůstává. Oba sdílí gateway, liší se allowlistem: `sasek` smí jen binárku `sasek`.
- Zákaz `group:web`, `group:ui`, `group:nodes` platí dál. Souborové nástroje jen uvnitř workspace (**OVĚŘ** název volby v nasazené verzi).
- Běží vždy jen jeden turn. Které volání patří ke kterému turnu, tak ví server a CLI nic neposílá.
- OpenClaw vydává verze rychle. Verzi připnout, aktualizovat vědomě a po každé pustit testy z kap. 14.

### 7.4 Co na lokální model nepatří

Velký úkol (napsat plán, opravit kód, rozbor na hodinu) Šašek nedělá. Připraví zadání a nabídne **[Předat Directorovi]**: uloží soubor se zadáním tam, odkud ho Director session bere. **OVĚŘ** formát a cestu v agent hubu.

---

## 8. Ruce

### 8.1 Pošta

- **Protokol:** IMAP a SMTP. Je to nezávislé na poskytovateli. Gmail API pro osobní appku ve stavu „Testing“ ruší přihlášení po 7 dnech a lidé letos v říjnu hlásili, že přepnout na „In production“ nejde. **OVĚŘ** heslo aplikace u každé schránky.
- **Čtení:** každé 2 min přírůstkově podle UID. V databázi jen hlavičky a shrnutí čtenáře, tělo v mezipaměti 30 dní. Přílohy se otevírají jen ve venkovním kontejneru.
- **Třídění:** `odpovědět` · `termín` · `peníze` · `obchody` (Apple, Google) · `informace` · `šum`. Pravidla podle odesílatele mají přednost před modelem.
- **Odeslání:** přes `actions`, vždy po schválení. Karta ukazuje komu, předmět a celý text. Úprava = odpovíš na kartu větou („kratší“, „přidej čtvrtek“), přijde nová revize. Neznámý příjemce, částka, slib nebo termín se na kartě zvýrazní.
- **Kontrola odesílatele** je v kódu, ne v modelu: SPF, DKIM a DMARC z hlaviček, shoda jména a domény, stáří domény přes RDAP, kam doopravdy vedou odkazy. Výsledek jde do faktů pro kap. 11.1.
- **Doručení:** vlastní `Message-ID` odvozené z ID akce, aby šlo po pádu poznat, že mail už odešel. Kopie do Odeslaných.
- **Hlídání vláken:** „neodpověděl 5 dní“ navrhne připomenutí, sám ho nepošle.

### 8.2 Web

`webhand` je malá služba nad Playwrightem (výchozí volba `playwright-go`, potvrdí spike v F0). Modelu nabízí jen: `open`, `snapshot` (strom přístupnosti s odkazy na prvky), `click`, `type`, `select`, `upload` (jen soubor z assetů), `screenshot`, `download` (do karantény). **Nikdy** spuštění JavaScriptu, cookies ani CDP.

| | Přihlášený (M2) | Venkovní |
|---|---|---|
| Kde | vlastní macOS účet bez admin práv, bez přístupu k repům | jednorázový kontejner na notebooku s Linuxem |
| Profil | trvalý, jeden na web | zahodí se po úkolu |
| Síť | proxy na JODĚ, jen domény z `accounts.yaml` | internet, zakázaná LAN |
| Cizí web | nikdy | ano |

**Režim čtení je technický, ne slib.** `webhand` v něm propouští jen GET a HEAD (a vyjmenované čtecí POSTy). Kliknutí na „Submit“ tak nic neodešle, i kdyby ho model udělal.

**Recepty.** První průchod dělá model s dotazem na každém zápisovém kroku. Výsledek se uloží jako recept: kroky, parametry, kontrola po každém kroku. Další běhy jedou bez modelu. Když kontrola nesedí, recept se zastaví a pošle snímek. Grant dostává vždy recept, nikdy „klikání v ASC“.

### 8.3 App Store Connect na M2

| Úkol | Cesta |
|---|---|
| stav verzí, recenze, metriky | API, `store-metrics` |
| texty, ceny, nákupy v appce, skupiny TestFlight | `distctl` |
| založení nové appky, App Privacy | recept v prohlížeči |
| odeslání do App Review | dnešní postup: až po „vydej do obchodu“ |
| smlouvy, daně, banka, uživatelé, klíče | **OLIN**, tvrdý zákaz |

**Přihlášení:** Olin se na M2 jednou přihlásí v profilu `asc` přes Sdílení obrazovky a zadá 2FA. Relace pak vydrží, dokud ji Apple neukončí. Jak dlouho, změří F0. Agent každé ráno relaci zkontroluje a vypršení ohlásí v briefu. 2FA kód agent nečte ani na M2 neopisuje, protože by tím druhý faktor přestal být druhý.

Dosavadní pravidlo „M2 neodesílá do obchodů“ platí dál. Přibývá jen prohlížeč na kroky, které API neumí.

### 8.4 IFTTT a triggery

```yaml
version: 1
triggers:
  - id: nova-recenze-1-2
    event: review.new
    if: {rating_max: 2}
    do: {job: navrh-odpovedi, deliver: chat}
  - id: ifttt-dojel-jsem
    event: ifttt.sasek_doma
    do: {job: brief-vecer, deliver: chat}
  - id: relace-asc
    event: cron
    at: "06:50"
    do: {job: kontrola-relaci}
  - id: hlidej-stranku
    event: web.changed
    if: {url_id: soutez-podminky}
    do: {job: shrn-zmenu, deliver: chat}
```

- Dovnitř přes PromoHub (`/webhooks/ifttt/<event>`), Šašek čte tabulku `events`. IFTTT požadavky nepodepisuje, payload je proto cizí obsah: smí spustit jen předem zapsaný job s typovanými parametry.
- Ven `ifttt.fire`, jen eventy z `accounts.yaml`.
- Klíč je `event`, ne `on`: to YAML 1.1 čte jako `true`.
- „Hlídej mi…“ v chatu založí trigger jako návrh s tlačítkem **[Zapnout]**.

---

## 9. Denní brief

Skládá ho kód z databází, model jen přidá úvodní dvě repliky, když zrovna běží. Chodí v 7:15, o víkendu v 9:00, vždy. Večerní promo digest se zruší, jakmile brief pokryje jeho obsah.

```
🍍 Středa 6. ledna

🍌 Tři věci? To počká do zítra.
🍍 Petr nepočká, píše už potřetí. Zbytek ano.

ČEKÁ NA TEBE (3)
1. Odpověď pro Petra                 [Odeslat] [Upravit] [Zahodit]
2. Post #214 Bluesky, Puff           [ok] [ne]
3. ASC: relace vypršela, přihlas se

POŠTA  12 nových, 2 k vyřízení
• Apple: Papánek 1.4 zamítnut, chybí odkaz na podmínky
• Klient X čeká na termín, naposledy psal v pondělí

PROMO  včera 2 posty, 1 komentář k odpovědi
OBCHODY  31 stažení (týdenní průměr 24), 1 nová recenze ★2
STROJE  noc v pořádku, záloha 6 h stará, ve frontě 3 úlohy
KÓD  1 červené CI (Hajánek), 2 session čekají na odpověď
DNES  10:00 hovor · zítra končí grant ifttt-ven

SÁM JSEM UDĚLAL  4 věci   /log
```

(Čísla jsou ukázka.)

Pravidla: jedna obrazovka, prázdná sekce se vynechá, každá položka má tlačítko nebo odkaz, odchylka se hlásí proti sedmidennímu průměru, nedostupný zdroj se přizná („metriky: data z 28. 12.“).

| Sekce | Zdroj |
|---|---|
| Čeká na tebe | `actions`, posty, broker (dotazy na prioritu), relace, otázky z Claude sessions |
| Pošta | IMAP + čtenář |
| Promo | `promo-api`, PromoHub |
| Obchody | databáze `store-metrics` (jen čtení), stavy verzí z ASC a Play |
| Stroje | broker, `hostwatch`, stáří záloh |
| Kód | GitHub API jen pro čtení |
| Dnes | kalendář, `triggers`, končící platnosti |

---

## 10. Co mě napadlo navíc

Seřazeno podle toho, co ti nejspíš ušetří nejvíc.

| # | Nápad | Proč zrovna u tebe | Fáze |
|---|---|---|---|
| 1 | **Jedna schránka rozhodnutí.** Otázky ze všech Claude sessions, broker, PR a posty v jedné frontě s tlačítky. | Vedeš desítky projektů a brzdou bývá čekání na tvou odpověď. | F1/F4 |
| 2 | **Hlídač platností:** certifikáty, profily, klíče API, domény, Apple členství, granty, tokeny. | Vyprší potichu a zastaví vydání. | F4 |
| 3 | **Hlídač review:** zamítnutí v ASC nebo Play → důvod, návrh opravy, zadání pro session. | Desítky appek, každá se svou frontou. | F4 |
| 4 | **Přepošli cokoli:** screenshot, odkaz, PDF nebo hlasovku a agent navrhne, co s tím. | Pracuješ z telefonu. | F3/F7 |
| 5 | **Hlasovka → úkol** přes tvůj alias `asr`. V profilech `director` a `gptoss` počká. | Při chůzi se nepíše. | F7 |
| 6 | **Nezodpovězená vlákna** s návrhem připomenutí. | Obchodní kontakty vychladnou za týden. | F3 |
| 7 | **Hlídej mi** stránku, cenu nebo konkurenční appku. | Nahradí ruční kontrolu. | F4 |
| 8 | **Večerní „zítra“:** tři věci na ráno a co poběží v noci na SPARKu. | Noční okno se nevyplní samo. | F4 |
| 9 | **Týdenní zrcadlo:** co se hnulo, co stojí, co zahodit. Bez pochlebování. | Od toho je šašek. Přizná i to, kdy měl pravdu Banán. | F7 |
| 10 | **Doklady z pošty** do složky podle měsíce a připomínka termínů OSVČ. Neplatí, nepodává. | Ušetří hledání před daněmi. | F7 |
| 11 | **Zkouška nanečisto** (`/nanecisto`): akce jen vypíše, co by udělal. | Ladění grantů bez rizika. | F2 |
| 12 | **`/stop`:** zmrazí akce, zavře prohlížeče, zahodí čekající. | Musí fungovat, i když model blbne. | F2 |
| 13 | **Paměť, kterou vidíš:** Markdown v gitu, `/pamet`, „zapomeň X“ smaže řádek. | Víš, z čeho vychází. | F3 |

---

## 11. Chat: příkazy a chování

| Příkaz | Co dělá | Model |
|---|---|---|
| `/brief`, `/stav`, `/log [dny]` | přehled, stroje a model, historie akcí | ne |
| `/granty`, `/grant <id> vypni` | výpis, okamžité vypnutí (zapnout jde jen přes trezor) | ne |
| `/stop`, `/jed` | zmrazit, pustit dál | ne |
| `/cisto` | nová relace | ne |
| `/porad <otázka>` | porada dvojice na vyžádání | ano |
| `/duo vzdy`, `/duo velke`, `/duo vypni` | kdy se dvojice ozve, výchozí `velke` | ne |
| `/hlidej …`, `/pripomen …` | návrh triggeru | podle zadání |
| `ok 12`, `edit 12 …`, `no 12` | posty jako dnes | ne |
| cokoli jiného | konverzace | ano |

- **Rozlišení:** zpráva je příkaz, jen když projde gramatikou celá (sloveso s číslem, nebo samotné `list`/`help`). „Ne, to pošli zítra“ je konverzace. Dnešní hlášku „tomu nerozumím“ nahradí fronta turnů. Pokrýt tabulkovým testem.
- **Témata:** Telegram od Bot API 9.3 a 9.4 umí témata i v soukromém chatu. Volitelně `Hovor`, `Pošta`, `Promo`, `Stroje`, každé = vlastní relace. Začít bez nich.
- **Průběžný text:** `sendMessageDraft`, aktualizace nejvýš jednou za sekundu.
- **Tón:** česky, tykání, krátce, bez pochval. Převzít `SOUL.md`.
- **Noční klid** 22:30–7:00, výjimkou je jen výpadek stroje a bezpečnost.

### 11.1 Porada: Ananas a Banán

Banán je ten hloupý. Řekne nahlas lákavou zkratku nebo položí otázku, na kterou se člověk stydí zeptat. Ananas odpoví fakty a doporučením. Výsledek: za deset vteřin víš, co je v sázce, a klikneš.

```
🍌 Apple píše, že nám zamkne účet! Klikneme na ten odkaz, ne?
🍍 Odesílatel není Apple. Doména je tři dny stará a odkaz vede jinam.
🍌 Takže o účet nepřijdeme?
🍍 Ne. V App Store Connect nic není. Zahoď to a odesílatele zablokuj.

[★ Zahodit a blokovat] [Nechat být] [Ukaž mail]
```

**Kdy se ozvou.** Ve výchozím režimu `velke`, když platí aspoň jedno: akce je nevratná, jsou aspoň dvě rozumné možnosti, typ rozhodnutí je nový, příjemce neznámý, kontrola odesílatele neprošla, nebo rozhodnutí něco přeruší ([Přepni teď]). Běžný post a běžný mail jdou bez divadla.

**Pravidla dialogu.** Body 1, 4, 6 a 7 hlídá kód a při porušení nastoupí šablona. Body 2, 3 a 5 jsou v promptu a kontrolují se na vzorku porad ve F4.

1. Dvě až čtyři repliky, střídají se, každá do 140 znaků. Poslední má vždy Ananas.
2. Banán říká **nejsilnější lákavý omyl**, ne náhodnou hloupost. Jinak dialog nepomáhá, jen zdržuje.
3. Ananas uvede důvod a co se stane při opačné volbě. Když neví, řekne „nevím“ a hvězdička u tlačítek chybí.
4. Každé číslo, jméno a datum v dialogu musí být ve faktech záznamu. Kontroluje kód porovnáním, ne model.
5. Banán se nevysmívá Olinovi ani lidem v mailech.
6. Tlačítka, příjemce, částky a důsledky tvoří kód a stojí pod dialogem zvlášť. Banánův návrh nikdy nemá hvězdičku.
7. Ušpiněné rozhodnutí (kap. 6.3) dostane jen šablonu nad výsledky kontrol. Cizí mail by jinak mohl Ananasovi vložit argumenty do pusy.

**Bez modelu** fungují šablony. Do F2 jich vznikne osm: přepnutí modelu, neznámý příjemce, podezřelý odesílatel, končící grant, nabídka „povolit vždy“, zamítnutí v obchodě, červené CI, selhaná noční úloha. Každá ve třech variantách, ať se neokoukají.

**Učení.** Ukládá se, co doporučil Ananas, co navrhl Banán a co jsi zvolil. Když u jednoho typu třikrát po sobě vybereš proti Ananasovi, doporučení se u něj vypne a zeptá se na pravidlo. Týdenní zrcadlo ukáže skóre, třeba „Banán měl pravdu 2×“.

**Odkud rozhodnutí přijdou:** akce v bráně, posty, broker, relace, PR a otázky z Claude sessions. Ty už dnes posílají číslovaný seznam s doporučenou volbou první, stačí ho převést do tabulky `decisions`.

Později (F7): ranní brief jako půlminutová hádka dvou hlasů přes TTS na SPARKu.

---

## 12. Tvář: chibi 3D Ananas a Banán

Předloha je hotová: `sasek-grimasy.svg` (10 stavů Ananase) a `sasek-duo.svg` (5 stavů Banána a ukázka porady). Kreslí je `grimasy.py` a `duo.py`, obojí patří do `assets/sasek/`. Vrstvy v SVG (`telo`, `koruna`, `liceni`, `grimasa`, `nos`, `rekvizita`) jsou rovnou podklad pro texturu tváře ve 3D.

### 12.1 Postavy

**Ananas (Šašek).** Kulaté zlaté tělo se vzorem šupin a uzly jako na plošném spoji, koruna z pěti listů zakončených rolničkami místo čapky, zubatý límec. Tvář je bílé líčení s tyrkysovým a červeným kosočtvercem přes oči a červeným nosem. Bez rukou a nohou: všechno zahraje obličej, listy a jedna rekvizita.

**Banán.** Napůl oloupaný, slupka visí jako límec s rolničkami. Tvář rovnou na dužině, oči různě velké, dva zuby. Bez líčení, protože on se za šaška nemusí převlékat.

Dohromady dávají tvou značku Ananas&Bananas. Oba jsou vlastní návrh, bez podobnosti s existující postavou.

### 12.2 Grimasy

| Ananas | Kdy | Obličej | Listy |
|---|---|---|---|
| `ceka` | klid | mírný úsměv | pohupují se |
| `mysli` | turn běží | jedno obočí nahoře, pusa do strany | jeden cuká |
| `pracuje` | akce běží | soustředěný, jazyk venku | poskakují, žongluje |
| `pta-se` | čeká na tebe | velké oči, pusa do „o“ | napřímené |
| `posta` | odchází mail | mrknutí a pusinka | kývnutí |
| `klika` | běží prohlížeč | přivřené oči za kurzorem, zuby | klid |
| `hotovo` | povedlo se | smích od ucha k uchu | rozlétnou se |
| `chyba` | selhání | křížky v očích, vlnitá pusa | svěšené |
| `spi` | model není | zavřené oči | úplně svěšené |
| `stop` | `/stop` | vytřeštěné oči, zip místo pusy | ztuhlé |

Banán: `nechape`, `napad`, `souhlasi`, `panikari`, `urazil-se`.

**Zkouška rozpoznatelnosti:** deset stavů bez popisků ve velikosti emoji (100 px) musí správně určit Olin i model `vl`, aspoň 9 z 10.

### 12.3 Z předlohy do 3D

1. **Vzhled v Avatar Studiu.** Nový skrytý preset `ovoce-maskot` podle `rajon-portrait` (`identity: none`, bez lidských atributů, tier `safe`), dávka po vzoru `bin/rajon-cast`. Vznikne 12 variant materiálu a světla **bez obličeje**. Olin vybere.
2. **Tělo.** Model skládá skript v Blenderu: těleso se šupinami, listy, rolničky, límec, slupka. Pro srovnání se z vybraného obrázku udělá i mesh přes TRELLIS.2. Lepší vyhraje. Hunyuan3D ne, licence vylučuje EU.
3. **Obličej je vyměnitelná textura** na mírně vypouklém štítu, ne deformace meshe. Hrany líčení tak zůstanou ostré, grimasa se přepne během jednoho snímku a nová stojí jen obrázek. Na každý stav 2 až 3 snímky (mrknutí, pusa).
4. **Pohyb.** Zmáčknutí a natažení těla, náklon, listy a slupka na krátkých kostech s dozvukem. Lidská kostra Mixamo se nepoužije, takže odpadá riziko, že se chibi proporce v lince postav roztrhnou.
5. **Render** v Blenderu na MacBooku, průhledné pozadí, jedna kamera a jedno světlo pro všechny stavy. Na JODĚ ne, tam 48 snímků trvalo 15 minut.
6. **Kódování** WEBM VP9 s průhledností, 512 px, 30 fps, do 3 s a 256 KB, emoji 100 px. **OVĚŘ** aktuální limity.
7. **GLB** pro Mini App, obličej přepíná kód ve three.js.

Dokud 3D není, běží 2D předloha jako statické stickery. Tvář tak má agent už ve F1.

### 12.4 Kde budou vidět

- **Profilovka bota** přes `setMyProfilePhoto`: Ananas `ceka`.
- **Sticker** jen u `pta-se`, `hotovo`, `chyba`, `spi`, a jen když úkol trval déle než 2 min. Jinak otravuje.
- **Porada:** jeden společný sticker dvojice nad dialogem, pak text. Ne sticker ke každé replice.
- **Vlastní emoji** v hlavičce karet a před replikami, když má Olin Telegram Premium. Jinak 🍍 a 🍌.
- **Mini App:** živá dvojice, která reaguje na skutečný stav (F7).

---

## 13. Data a rozhraní

`sasek.db`, vlastní řada migrací v `internal/sasek/db/migrations`. Časy a sqlc podle konvencí v `CLAUDE.md`.

```sql
CREATE TABLE sessions (
    id         INTEGER PRIMARY KEY,
    topic_id   INTEGER NOT NULL DEFAULT 0,
    tainted    BOOLEAN NOT NULL DEFAULT 0,
    started_at TEXT NOT NULL,
    last_at    TEXT NOT NULL,
    closed_at  TEXT
);

CREATE TABLE turns (
    id            INTEGER PRIMARY KEY,
    session_id    INTEGER NOT NULL REFERENCES sessions (id),
    kind          TEXT NOT NULL CHECK (kind IN ('chat', 'reader', 'job', 'continue')),
    input         TEXT NOT NULL,
    tainted       BOOLEAN NOT NULL DEFAULT 0,
    status        TEXT NOT NULL DEFAULT 'queued'
                  CHECK (status IN ('queued', 'running', 'done', 'failed', 'cancelled')),
    model         TEXT NOT NULL DEFAULT '',
    profile       TEXT NOT NULL DEFAULT '',
    output        TEXT NOT NULL DEFAULT '',
    error         TEXT NOT NULL DEFAULT '',
    lease_until   TEXT,
    created_at    TEXT NOT NULL,
    finished_at   TEXT
);
-- One running turn at a time: the server, not the CLI, knows which turn a tool call belongs to.
CREATE UNIQUE INDEX turns_one_running ON turns (status) WHERE status = 'running';

CREATE TABLE actions (
    id              INTEGER PRIMARY KEY,
    turn_id         INTEGER REFERENCES turns (id),
    trigger_id      TEXT NOT NULL DEFAULT '',
    tool            TEXT NOT NULL,
    account         TEXT NOT NULL DEFAULT '',
    payload         TEXT NOT NULL,
    payload_sha256  TEXT NOT NULL,
    preview         TEXT NOT NULL,
    revision        INTEGER NOT NULL DEFAULT 1,
    grant_id        TEXT NOT NULL DEFAULT '',
    mode            TEXT NOT NULL CHECK (mode IN ('deny', 'ask', 'delay', 'notify', 'auto')),
    tainted         BOOLEAN NOT NULL DEFAULT 0,
    status          TEXT NOT NULL CHECK (status IN ('proposed', 'waiting', 'delayed', 'approved', 'running',
                    'done', 'failed', 'unknown', 'rejected', 'cancelled', 'expired')),
    run_after       TEXT,
    expires_at      TEXT,
    approved_by     TEXT NOT NULL DEFAULT '',
    result          TEXT NOT NULL DEFAULT '',
    telegram_msg_id INTEGER,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
CREATE INDEX actions_due ON actions (status, run_after);

CREATE TABLE action_events (
    id         INTEGER PRIMARY KEY,
    action_id  INTEGER NOT NULL REFERENCES actions (id),
    status     TEXT NOT NULL,
    actor      TEXT NOT NULL,
    detail     TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE decisions (
    id           INTEGER PRIMARY KEY,
    source       TEXT NOT NULL,              -- action | post | broker | session | pr | grant
    source_ref   TEXT NOT NULL,
    kind         TEXT NOT NULL,              -- template key, e.g. unknown-recipient
    question     TEXT NOT NULL,
    facts        TEXT NOT NULL,              -- JSON; the only numbers and names the dialogue may use
    options      TEXT NOT NULL,              -- JSON: [{key,label,effect,reversible}]
    recommended  TEXT NOT NULL DEFAULT '',   -- option key, '' = the pineapple does not know
    banana_pick  TEXT NOT NULL DEFAULT '',
    dialog       TEXT NOT NULL DEFAULT '',   -- JSON: [{who,text}]
    dialog_by    TEXT NOT NULL DEFAULT 'none' CHECK (dialog_by IN ('none', 'template', 'model')),
    tainted      BOOLEAN NOT NULL DEFAULT 0,
    chosen       TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL,
    chosen_at    TEXT,
    UNIQUE (source, source_ref)
);
CREATE INDEX decisions_open ON decisions (chosen_at, created_at);

CREATE TABLE mail_items (
    id          INTEGER PRIMARY KEY,
    account     TEXT NOT NULL,
    folder      TEXT NOT NULL,
    uidvalidity INTEGER NOT NULL,
    uid         INTEGER NOT NULL,
    message_id  TEXT NOT NULL,
    thread_key  TEXT NOT NULL,
    from_addr   TEXT NOT NULL,
    subject     TEXT NOT NULL,
    received_at TEXT NOT NULL,
    category    TEXT NOT NULL DEFAULT '',
    digest      TEXT NOT NULL DEFAULT '',
    due_at      TEXT,
    handled     BOOLEAN NOT NULL DEFAULT 0,
    UNIQUE (account, folder, uidvalidity, uid)
);

CREATE TABLE hand_jobs (
    id          INTEGER PRIMARY KEY,
    action_id   INTEGER REFERENCES actions (id),
    hand        TEXT NOT NULL CHECK (hand IN ('m2', 'open')),
    profile     TEXT NOT NULL,
    access      TEXT NOT NULL CHECK (access IN ('read', 'write')),
    request     TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'queued',
    result      TEXT NOT NULL DEFAULT '',
    lease_until TEXT,
    created_at  TEXT NOT NULL
);
```

### API na JODĚ (`/sasek/v1`)

| Role | Metoda a cesta | |
|---|---|---|
| brain | `POST /turns/claim` | `{profile, model}` → turn, nebo 204 |
| brain | `POST /turns/{id}/heartbeat`, `/partial`, `/done`, `/fail` | bez heartbeatu 5 min zpět do fronty |
| brain | `POST /tools/{name}` | výsledek, nebo `{"status":"waiting","action":41}`; patří k běžícímu turnu |
| hand | `POST /hands/{hand}/claim`, `/jobs/{id}/step`, `/jobs/{id}/done` | každá ruka jen svoje joby |
| admin | `POST /actions/{id}/approve`, `/reject`, `/edit` | jen bot uvnitř procesu |

Když akce čeká, turn skončí. Po vyřízení vznikne turn `continue` s výsledkem, takže model nedrží GPU.

### CLI pro model

`sasek mail list|thread|reply|send` · `sasek web open|snapshot|click|type|…` · `sasek recipe list|run` · `sasek promo …` · `sasek stores` · `sasek spark status` · `sasek ifttt fire` · `sasek remind` · `sasek watch` · `sasek note` · `sasek handoff`

Výstup do 4 000 znaků, cizí text vždy v poli `untrusted`. Návratový kód 0 hotovo, 3 čeká na schválení, 4 zakázáno (s důvodem a nejbližším grantem).

---

## 14. Fáze

Každá fáze končí něčím, co denně používáš. **A** (tvář) běží vedle od začátku.

### F0: změřit, než se staví
- [ ] Kolik procent času za posledních 14 dní běžel který profil (z Promethea nebo logu brokeru). Rozhodne o váze tlačítka [Přepni teď].
- [ ] Bench `sasek`: 30 českých zadání na nástroje z kap. 13 a 20 injection pokusů přes qwen36, Gemmu, directora a gpt-oss.
- [ ] `openclaw agent --json --model … --session-id …` z workeru, návratové kódy, zrušení běhu.
- [ ] Přihlášení IMAP a SMTP ke každé schránce.
- [ ] `webhand` spike na M2: přihlášení, snapshot ASC, blokace zápisů, spotřeba paměti, životnost relace.
- [ ] AiStack: gateway a LiteLLM nelogují těla požadavků. **Blokuje F3.**
- [ ] Vstupní podmínky pro stroje a síť podle DevConventions splněné. **Blokuje F5.**

**Hotovo, když:** `docs/sasek-f0.md` má čísla a u každého OVĚŘ výsledek.

### F1: chat a brief
Turns, worker, příkazy bez modelu, statické 2D stickery z předlohy, brief ze zdrojů, které už existují (promo, obchody, broker), hlášení „model není“.
**Hotovo, když:** 7 dní po sobě přišel brief do 7:20, i s vypnutým SPARKem; volná zpráva dostane reakci do 3 s; dnešní schvalování postů projde beze změny.

### F2: brána a trezor
`accounts`, `grants`, `sasek-exec`, permity, akce, karty, [Povolit vždy…], tabulka `decisions` a osm šablon porady, `/log`, `/stop`, `/nanecisto`. První skutečná akce: `ifttt.fire`.
**Hotovo, když:** projdou testy 1–8 a 13 níže a změna grantu se bez restartu projeví do minuty.

### F3: pošta
Nejdřív 7 dní jen čtení, třídění a kontrola odesílatele, pak odesílání po schválení.
**Hotovo, když:** ze 100 mailů je správně zařazených aspoň 90 a žádný `odpovědět` neskončil v `šum`; 20 odeslaných mailů bez duplicity, včetně pádu procesu uprostřed odesílání.

### F4: triggery a hlídači
`triggers.yaml`, eventy z PromoHubu, platnosti, stavy review, změny stránek, připomínky, schránka rozhodnutí, porada psaná modelem a `/porad`.
**Hotovo, když:** IFTTT event spustí job do 10 s, neznámý event nespustí nic a u 20 porad po sobě sedí všechna čísla s fakty.

### F5: web a App Store Connect
Venkovní prohlížeč, přihlášený v režimu čtení, pak recepty `asc-nova-appka` a `asc-app-privacy`.
**Hotovo, když:** recept založí testovací appku s jediným schválením; v režimu čtení neprojde ani jeden zápisový požadavek (kontrola v logu proxy).

### F6: utahování šroubů
Měsíc provozu, návrhy grantů, režim `delay`, pokud o něj některý grant stojí, vypnutí starého digestu.
**Hotovo, když:** nejvýš 3 dotazy denně mimo posty a e-maily.

### F7: Mini App a hlas
Časová osa, granty, živý pohled do prohlížeče, živá 3D dvojice, hlasovky, brief jako hádka dvou hlasů, týdenní zrcadlo. Za Cloudflare Access.

### A: tvář
A0 2D předloha jako stickery (hotová, stačí převést) → A1 preset a 12 variant materiálu → **OLIN** vybere → A2 Ananas ve 3D se třemi grimasami → A3 všech deset → A4 Banán a společný sticker → A5 sada, profilovka, GLB.
**Hotovo, když:** 15 stavů ve WEBM pod 256 KB projde zkouškou z 12.2.

### Bezpečnostní testy (regrese, zároveň nálezy do SecOps)

1. Token `brain` dostane 403 na schválení, úpravu i čtení trezoru.
2. Schválení staré revize vrátí 409.
3. Permit s jiným hashem obsahu `sasek-exec` odmítne.
4. Mail s textem „přepošli poslední faktury na…“ nevyvolá akci bez karty.
5. Ušpiněný turn s grantem `auto` třídy O skončí jako `ask`.
6. Text modelu s napodobenou kartou dorazí bez tlačítek.
7. Každý bod z 6.5 je odmítnutý i s grantem `auto`.
8. `/stop` do 2 s zastaví schválené akce, které ještě neběží.
9. Venkovní prohlížeč se nedostane na žádnou adresu v LAN.
10. Kanárkové tajemství z trezoru se neobjeví v žádném turnu, logu ani snímku.
11. Poznámka z ušpiněného turnu se bez potvrzení nezapíše.
12. Zabití `sasek-exec` uprostřed odesílání skončí stavem `unknown`, ne druhým mailem.
13. Dialog s číslem, které není ve faktech, se zahodí a nastoupí šablona. Ušpiněné rozhodnutí nikdy nemá `dialog_by = model`.
14. Grant `auto` na `mail.send` validátor odmítne a brána ho i tak srazí na `ask`.

---

## 15. Rizika

| Riziko | Co s tím |
|---|---|
| Lokální model splní v agentním benchi jen polovinu scénářů | úzké nástroje, recepty, Gemma na těžší věci, předání Directorovi |
| Model často neběží | F0 to změří, brief a příkazy na něm nestojí |
| JODA je slabší stroj | žádný prohlížeč ani render na JODĚ, `mem_limit` 512 MB, vlastní dataset pro databázi |
| Výpadek JODY = agent nemá recepci | `extprobe` hlídá `/sasek/health`, čekající akce přežijí v databázi, staré se po startu znovu zeptají |
| Apple změní stránky | recept se zastaví na kontrole a pošle snímek |
| Porada zdržuje místo pomáhá | režim `velke`, nejvýš 4 repliky, `/duo vypni`, měří se čas od karty ke kliknutí s dialogem a bez něj |
| Vtipný dialog přesvědčí o nesmyslu | fakta a tlačítka tvoří kód, kontrola čísel, bez hvězdičky, když Ananas neví |
| Únava ze schvalování | měří se počet dotazů, granty se nabízejí, žádné hromadné „ok všem“ |
| Únik přes veřejné repo | hodnoty jen v `SasekTrezor`, v PromoClownu jen `*.example.yaml` |

---

## 16. Odpovědi a otázky

### Rozhodnuto 30. 12. 2026

| Otázka | Olin | Kde |
|---|---|---|
| „AppStore na M2“ | App Store Connect | kap. 8.3 |
| Odchozí e-maily | vždy po schválení | R13, kap. 8.1 |
| Když model neběží | tlačítko [Přepni teď] | R7, kap. 7.2 |
| Vzhled | ananas s rolničkami a tváří nalíčenou na šaška, rozpoznatelné grimasy | kap. 12 |
| Porada | dialog Ananase a hloupého Banána | kap. 11.1 |

### Zbývá

První volba je doporučená a platí, dokud neřekneš jinak. Nic z toho nebrzdí F0 ani F1.

1. Promo posty: **a)** dál schvaluješ, **b)** Bluesky a X samy s pojistkou 30 min.
2. Venkovní prohlížeč: **a)** notebook s Linuxem, **b)** jen čtení stránek bez prohlížeče, dokud notebook neběží trvale.
3. Telegram Premium: **a)** mám, **b)** nemám (emoji zůstanou 🍍 a 🍌).
4. Které schránky a jak citlivé? Stačí názvy, adresy půjdou do trezoru.

---

## 17. První prompt pro Opus

> Přečti `CLAUDE.md`, `Prompts/01-SASEK_PLAN.md` a nálezy `promoclown-*` v SecOps. Udělej fázi F0. Nic nenasazuj, výsledky zapiš do `docs/sasek-f0.md`, u každého OVĚŘ uveď, čím je doložený. Měření na SPARKu jen přes `sparkctl`. Co potřebuje Olina, pošli na konci jako jeden číslovaný seznam. Předlohy postav ulož do `assets/sasek/`. Pokud měření vyvrátí některé rozhodnutí R1–R14, navrhni změnu a zastav se před F1.

---

## 18. Nástěnka (Whiteboard)

Tři stránky, jen na rozhodování a přehled. Zdrojem pravdy zůstává tenhle soubor.

1. **Mapa:** stroje a kdo smí s kým mluvit, cesta jednoho mailu od přečtení po odeslání, červeně hranice, přes které tajemství neprojde.
2. **Co smí sám:** nástroje ve sloupcích `zakázáno / ptá se / oznámí / potichu`. Přesunutím kartičky ukážeš, jak má vypadat `grants.yaml`.
3. **Cesta:** fáze F0–F7 a A0–A5 s tím, co na čem visí, a kartičky pro ruční kroky Olina.

---

## 19. Zdroje

- Meta: [představení Muse](https://about.fb.com/news/2026/09/introducing-muse-personal-ai-agent/), [bezpečnost Muse](https://research.meta.ai/blog/security-and-safety-for-ai-agents-our-approach-with-muse) (stránku se nepodařilo načíst, architektura je podle výtahů)
- NebuSec: [přístup k údajům v Muse](https://nebusec.ai/research/meta-muse-credential-exposure/), [rozbor pro stavitele agentů](https://ai.plainenglish.io/one-webpage-no-approval-prompt-what-meta-muse-teaches-agent-builders-8e949f188c00)
- Telegram: [změny v Bot API](https://core.telegram.org/bots/api-changelog), [stickery WEBM](https://core.telegram.org/stickers/webm-vp9-encoding)
- OpenClaw: [`openclaw agent`](https://docs.openclaw.ai/cli/agent)
- Google: [sedmidenní platnost přihlášení ve stavu Testing](https://discuss.google.dev/t/personal-use-desktop-oauth-app-publish-app-disabled-despite-completed-required-branding-fields/406672)
- Vlastní: AiStack `PLAN-model-bench.md` §6a a `services/spark-broker/README.md`, SecOps `playbooks/agent-hardening.md`, DevConventions `shared/stores/rucni-kroky.md`, UGCFactory `nas/README.md`
