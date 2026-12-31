# Šašek

Osobní agent ve stejném chatu jako schvalování postů. Plán: [`Prompts/01-SASEK_PLAN.md`](../Prompts/01-SASEK_PLAN.md), měření: [`sasek-f0.md`](sasek-f0.md). Hotové jsou fáze F1 (konverzace, příkazy bez modelu, ranní brief) a F2 (brána a trezor). Jediná akce ven je zatím `ifttt.fire`.

## Jak to běží

1. Zpráva, která není příkaz k postu, se uloží jako turn do `sasek.db` na JODĚ. Bot hned reaguje 👀.
2. `sasek-brain` na SPARKu se každé 2 s ptá na práci. Turn dostane, jen když broker drží profil s modelem.
3. Odpověď agenta `sasek` (OpenClaw, jediný nástroj je příkaz `sasek`) přijde do chatu jako prostý text bez tlačítek.
4. Když model neběží, bot řekne proč a nabídne **[Počkám]** a **[Přepni teď]**. To druhé si u brokeru vyžádá okno na 20 minut s tvou zprávou jako citací.

| Příkaz | Co dělá |
|---|---|
| `/brief` | přehled hned; sám chodí 7:15, o víkendu 9:00 |
| `/stav` | stroje, model, fronta |
| `/log 7` | zprávy za posledních 7 dní |
| `/cisto` | nová konverzace |
| `/granty`, `/grant ID vypni` | co agent smí; vypnutí platí hned, zapnout jde jen změnou v trezoru |
| `/stop`, `/jed` | zastaví a zahodí, co ještě neběží; pustí dál |
| `/nanecisto`, `/nanecisto vypni` | akce se jen vypíšou, nic se neprovede |
| `/duo vzdy\|velke\|vypni` | kdy se ozve Ananas s Banánem |

`ne 12 důvod` a `ano 12 …` s dalším textem jsou nově konverzace, protože to bývá běžná věta. Zamítnutí s důvodem: `no 12 důvod` nebo `ne #12 důvod`. Samotné `ne 12` a `ano 12` fungují dál.

## Brána a trezor

- Model zavolá `sasek ifttt fire …`. O všem rozhodne `promo-api` podle grantů: `deny`, `ask` (karta s tlačítky), `notify` (provede a napíše), `auto` (provede potichu). Co žádný grant nepovoluje, je zakázané.
- Schválenou akci podepíše a pošle `sasek-exec`. Ten jediný má klíč k trezoru, ověří podpis i obsah a každou revizi spustí nejvýš jednou. Když neví, jestli to prošlo, napíše ❓ a nic neopakuje.
- E-mail a zveřejnění postu se ptají vždy. Platby, hesla, smlouvy, mazání a změna grantů jsou zakázané v kódu a grant je neodemkne (`internal/sasek/policy/tools.go`).
- Konverzace, která četla cizí text, se u akcí ven vždycky zeptá. Čistý stůl udělá `/cisto`.

Trezor je privátní repo `SasekTrezor`: `accounts.yaml` (co existuje), `grants.yaml` (co se smí), `grants.d/` (granty z tlačítka) a `secrets.sops.yaml` (šifrované hodnoty). Vzor je v [`deploy/vault/example`](../deploy/vault/example).

| Co | Jak |
|---|---|
| změnit granty | upravit v trezoru, `make deploy-vault`; do minuty platí a bot pošle rozdíl |
| uložit tajemství | zkopírovat hodnotu do schránky a `pbpaste \| ssh joda docker exec -i sasek-exec sasek-exec secret set ifttt_key` |
| která tajemství jsou uložená | `ssh joda docker exec sasek-exec sasek-exec secret list` |

Rozbitý soubor se nenačte a platí předchozí granty. Privátní klíč leží jen na JODĚ v `keys/age.key`, záloha je v Bitwardenu. Bez něj se tajemství nedají přečíst a musí se zadat znovu.

## Zapnutí

Bez `SASEK_BRAIN_TOKEN` je Šašek vypnutý a bot se chová jako dřív.

1. JODA, `deploy/promo-api/.env`: `SASEK_BRAIN_TOKEN`, `SASEK_BROKER_URL`, `SASEK_METRICS_DIR` a `SASEK_METRICS_CSV` podle `.env.example`. Pak `make deploy-promo-api`.
2. SPARK: `make deploy-spark`, do `~/.config/promoclown/sasek.env` stejný token a adresa JODY.
3. SPARK, agent v OpenClaw: `openclaw config patch --file ~/.config/promoclown/openclaw-patches/04-sasek.json5`, restart gateway, znovu `make deploy-spark` (spustí `sasek-brain`).

Patch 04 zároveň výslovně připisuje heartbeat, Telegram a systémové úlohy agentovi `main`. Se dvěma agenty je OpenClaw sám nepřiřadí a heartbeat by zdědil i `sasek`. Kontrola: `openclaw cron list --all` nesmí ukázat `heartbeat-sasek`.

Zapnuto od 31. 12. 2026, brána taky.

Brána navíc: na JODĚ `SASEK_PERMIT_KEY` a `COMPOSE_PROFILES=sasek`, soubory trezoru ve `vault/`, `docker compose run --rm sasek-exec keygen`. Na SPARKu patch `05-sasek-gate.json5` a `openclaw approvals allowlist add --agent sasek ~/.local/bin/sasek`.

Vypnutí: smazat `SASEK_PERMIT_KEY` (jen brána) nebo `SASEK_BRAIN_TOKEN` (celý Šašek) na JODĚ a znovu nasadit.

Odchylky od plánu: `sasek-exec` běží pod stejným uid jako `promo-api` a klíč chrání to, že je připojený jen do jeho kontejneru. Po schválení nevzniká turn `continue`, výsledek přijde do karty a model ho uvidí u další zprávy. Prodloužení končícího grantu je zatím jen upozornění bez tlačítka, úprava obsahu z karty přijde s poštou ve F3.

## Kde hledat chybu

- `/stav` řekne „Mozek se nehlásí“: `journalctl --user -u sasek-brain` na SPARKu.
- `GET /sasek/health` na promo-api vrací, jestli se mozek ozval za poslední minutu.
- Stickery se kreslí z `assets/sasek` skriptem `internal/sasek/stickers/render.sh`.
