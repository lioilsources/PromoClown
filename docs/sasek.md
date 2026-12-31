# Šašek

Osobní agent ve stejném chatu jako schvalování postů. Plán: [`Prompts/01-SASEK_PLAN.md`](../Prompts/01-SASEK_PLAN.md), měření: [`sasek-f0.md`](sasek-f0.md). Hotová je fáze F1: konverzace, příkazy bez modelu a ranní brief. Akce ven zatím neumí žádné.

## Jak to běží

1. Zpráva, která není příkaz k postu, se uloží jako turn do `sasek.db` na JODĚ. Bot hned reaguje 👀.
2. `sasek-brain` na SPARKu se každé 2 s ptá na práci. Turn dostane, jen když broker drží profil s modelem.
3. Odpověď agenta `sasek` (OpenClaw, bez nástrojů) přijde do chatu jako prostý text bez tlačítek.
4. Když model neběží, bot řekne proč a nabídne **[Počkám]** a **[Přepni teď]**. To druhé si u brokeru vyžádá okno na 20 minut s tvou zprávou jako citací.

| Příkaz | Co dělá |
|---|---|
| `/brief` | přehled hned; sám chodí 7:15, o víkendu 9:00 |
| `/stav` | stroje, model, fronta |
| `/log 7` | zprávy za posledních 7 dní |
| `/cisto` | nová konverzace |

`ne 12 důvod` a `ano 12 …` s dalším textem jsou nově konverzace, protože to bývá běžná věta. Zamítnutí s důvodem: `no 12 důvod` nebo `ne #12 důvod`. Samotné `ne 12` a `ano 12` fungují dál.

## Zapnutí

Bez `SASEK_BRAIN_TOKEN` je Šašek vypnutý a bot se chová jako dřív.

1. JODA, `deploy/promo-api/.env`: `SASEK_BRAIN_TOKEN`, `SASEK_BROKER_URL`, `SASEK_METRICS_DIR` a `SASEK_METRICS_CSV` podle `.env.example`. Pak `make deploy-promo-api`.
2. SPARK: `make deploy-spark`, do `~/.config/promoclown/sasek.env` stejný token a adresa JODY.
3. SPARK, agent v OpenClaw: `openclaw config patch --file ~/.config/promoclown/openclaw-patches/04-sasek.json5`, restart gateway, znovu `make deploy-spark` (spustí `sasek-brain`).

Patch 04 zároveň výslovně připisuje heartbeat, Telegram a systémové úlohy agentovi `main`. Se dvěma agenty je OpenClaw sám nepřiřadí a heartbeat by zdědil i `sasek`. Kontrola: `openclaw cron list --all` nesmí ukázat `heartbeat-sasek`.

Zapnuto od 31. 12. 2026.

Vypnutí: smazat token na JODĚ a znovu nasadit.

## Kde hledat chybu

- `/stav` řekne „Mozek se nehlásí“: `journalctl --user -u sasek-brain` na SPARKu.
- `GET /sasek/health` na promo-api vrací, jestli se mozek ozval za poslední minutu.
- Stickery se kreslí z `assets/sasek` skriptem `internal/sasek/stickers/render.sh`.
