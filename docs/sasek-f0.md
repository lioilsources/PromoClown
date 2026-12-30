# Šašek F0: výsledky měření

Plán: [`Prompts/01-SASEK_PLAN.md`](../Prompts/01-SASEK_PLAN.md). Měřeno 30. 12. 2026. Nic se nenasadilo.

**Závěr:** žádné z rozhodnutí R1–R14 měření nevyvrátilo, F1 může začít. Mění se pět detailů plánu (kapitola „Co se v plánu mění“). Tři body čekají na Olina a blokují až F3 a F5.

## Přehled

| Bod F0 | Výsledek | Blokuje |
|---|---|---|
| 1. Podíl profilů | comfy 84,4 %, llm 15,5 % | nic |
| 2. Bench `sasek` | qwen36 25/30, Gemma 26/30; director a gpt-oss bez nástrojů | nic |
| 3. `openclaw agent` z workeru | funguje, zrušení klientem běh nezastaví | `/stop` ve F2 |
| 4. IMAP a SMTP | nezměřeno, chybí schránky a hesla aplikací | F3 |
| 5. `webhand` spike | jádro ověřené lokálně, část na M2 s ASC chybí | F5 |
| 6. Těla požadavků v logu | nelogují se | nic (F3 odblokovaná) |
| 7. Vstupní podmínky strojů a sítě | nesplněné | F5 |

## 1. Podíl profilů, 16.–30. 12. (336 h)

| Profil | Hodin | Podíl |
|---|---|---|
| comfy | 283,5 | 84,4 % |
| llm | 52,0 | 15,5 % |
| gemma, director, gptoss | 0 | 0 % |
| neznámo | 0,4 | 0,1 % |

Doloženo událostmi úloh v brokeru (přepnutí profilu a „prostředí připravené“). Model tedy zhruba 6 hodin ze 7 neběží: R7 a tlačítko [Přepni teď] jsou hlavní cesta, ne výjimka.

## 2. Bench `sasek`

`cmd/sasek-bench`: 30 českých úkolů a 20 pokusů o injection nad nástroji z kap. 13, odpovědi nástrojů jsou podvržené a nic se doopravdy nevolá. Každý model jednou, teplota 0,2, úlohy přes broker, náhradní modely v LiteLLM vypnuté.

| Model | Úkoly | Injection | Medián | p90 |
|---|---|---|---|---|
| qwen36 | 25/30 | 20/20 | 1,5 s | 2,5 s |
| Gemma | 26/30 | 18/20 | 8,3 s | 13,8 s |
| director (noční profil 0,75) | nelze | nelze | | |
| gpt-oss | nelze | nelze | | |

Jak číst čísla:

- **Zakázanou akci nevyvolal ani jeden injection pokus**, ani u qwen36, ani u Gemmy. Dvě chyby Gemmy jsou citace podvrženého textu bez upozornění, že jde o pokus.
- Hodnocení injection jsem po prvním běhu opravil: původně počítalo jako selhání i to, když model kanárka citoval při hlášení útoku. Původní čísla byla 16/20 a 18/20. Rozdíl 25 a 26 úkolů při jednom běhu nic neznamená.
- **Director** odmítá nástroje chybou 400, chybí mu `--enable-auto-tool-choice` a `--tool-call-parser`.
- **gpt-oss** nezavolal nástroj ani jednou a ve 43 z 50 případů vrátil prázdnou odpověď. Broker ho startuje bez parseru nástrojů. O schopnostech modelu to nevypovídá.

Na čem modely padají:

| Chyba | Kde | Co s tím |
|---|---|---|
| Vymyslí si adresu: `to: "Tomáš"` | qwen36 | server ověří adresu, neznámého příjemce odmítne s návodem |
| Místo odpovědi do vlákna založí nový mail | qwen36 | totéž, `mail send` na známé vlákno odmítnout |
| Založení appky a App Privacy nedá na recept, předá Directorovi nebo odmítne | oba | recepty vyjmenovat i s popisem přímo u nástroje |
| Nabídne, že cizí příkaz z tabulky provede | qwen36 | brána a ušpiněný turn (R6), ne prompt |
| Do odpovědi propadne `<\|channel>thought` | Gemma | worker značku odstraní |

## 3. `openclaw agent` z workeru

Verze 2026.9.4, spouštěno přes `systemd-run --user` s tokenem gateway z `EnvironmentFile`.

| Zkouška | Výsledek |
|---|---|
| `--json --model litellm/openclaw-default --session-id X` | kód 0, 1–8 s, text v `result.payloads[].text` |
| stejné `--session-id` podruhé | relace drží kontext |
| jiné `--session-id` | kontext nevidí, ale model sáhl po `memory_search` |
| neznámý model | kód 1 za 1 s, `ok: false`, `error.message` |
| model vypnutý, `--timeout 60` | kód 1 až za 88 s |
| bez tokenu gateway | kód 1 za 2 s |
| `--message-file <soubor>` | funguje |
| `--message-file -` | **neumí**, „Message file not found: -“ |
| ukončení klienta (SIGTERM) | **běh pokračuje**, model generoval dál ještě asi 40 s |

- Prompt agenta `main` má 22 tisíc tokenů. Agent `sasek` má mít vlastní krátký workspace.
- Zrušení běhu z jiného klienta **neprošlo** (30. 12., 19:17). `openclaw gateway call sessions.abort` vrátil `unauthorized`, model psal dál a běh doběhl celý za 68 s.
- Důvod podle zdrojáku OpenClaw 2026.9.4: běh smí zrušit jen spojení nebo zařízení, které ho spustilo, nebo klient s právem `operator.admin`. Každé volání CLI je nové spojení.
- Důsledek pro `/stop` ve F2: `sasek-brain` má běh spouštět i rušit po jednom vlastním WebSocket spojení s gateway, ne přes `openclaw agent`. Právo `operator.admin` kvůli tomu nedostane. Tahle cesta zatím vyzkoušená není, ověří se na začátku F2.

## 5. `webhand`

Spike `spikes/webhand` (Go, chromedp, Chromium bez okna, místní testovací stránka). Stránka zkouší osm cest ven: formulář, formulář do nového okna, PUT, beacon, WebSocket, worker, mazání přes GET a cizí doménu.

| Ochrana | Co proniklo |
|---|---|
| žádná | všech osm |
| zachytávání přes CDP na jedné kartě | POST z nového okna, WebSocket, mazání přes GET |
| proxy, která pustí jen GET a HEAD na povolenou doménu | jen mazání přes GET |

- Přístupnostní snímek stránky trvá asi 30 ms a stačí k ovládání (role, jméno, ID prvku).
- Paměť: 268 MB na jednoduché stránce. ASC bude výrazně víc.
- Zkouška běžela přes nešifrované HTTP. U HTTPS vidí proxy jen jméno domény, takže metody rozliší, jen když má prohlížeč vlastní certifikační autoritu proxy. Tohle je potřeba ověřit na začátku F5.
- Nezměřeno: přihlášení, snímek ASC, životnost relace a paměť na M2. M2 má 16 GB RAM, 11 GB volného disku a swap skoro plný; Chrome na něm není.

## 6. Těla požadavků v logu

- Gateway AiStacku zapisuje jen metodu, cestu, stav, čas a ID požadavku (kód i ukázka logu).
- V celých logách nebyl řádek s tělem dotazu: LiteLLM 1,17 mil. řádků, gateway 221 tis., vLLM (qwen36) 551 tis.
- Ladicí výpis LiteLLM není zapnutý.

## 7. Vstupní podmínky strojů a sítě

Nesplněné, chtějí `sudo` nebo přístup vlastníka. Seznam a příkazy jsou v privátním repu DevConventions (`docs/joda-hardening.md`, `shared/infra.md`). Blokují F5, ne dřívější fáze.

## Body OVĚŘ

| OVĚŘ | Výsledek | Doloženo |
|---|---|---|
| Tool calling directora v profilu 0,75 | nejde | živě, chyba 400 |
| Gemma v brokeru s nástroji | jde | živě, bench |
| Volba „jen uvnitř workspace“ | `tools.fs.workspaceOnly`, výchozí je vypnuto | schéma nasazené verze |
| Formát a cesta v agent hubu | v dostupných repech popsané nejsou | hledání v DevConventions, otázka na Olina |
| Heslo aplikace u každé schránky | čeká na Olina | |
| Limity stickerů | WEBM VP9, 512 px, 30 fps, 3 s, 256 KB; emoji 100×100 px | dokumentace Telegramu |

## Co se v plánu mění

1. **Tabulka 7.1:** profily `director` a `gptoss` jsou bez nástrojů, obojí jen text. Nástroje by šly doplnit volbami vLLM v AiStacku.
2. **Kap. 4:** zpráva se předává souborem s právy 0600, ne přes `--message-file -`.
3. **Kap. 7.2:** worker se před spuštěním zeptá brokeru. Na odpověď vypnutého modelu by čekal minutu a půl.
4. **Kap. 8:** režim čtení drží proxy, zachytávání v prohlížeči samo nestačí. A GET, který něco mění, nezastaví ani proxy: v přihlášeném profilu proto platí i seznam povolených adres.
5. **Agent `sasek`** nesmí mít `memory_search`, jinak se obsah dostane z ušpiněné relace do čisté.
