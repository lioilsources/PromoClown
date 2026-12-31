# ROADMAP — PromoClown

Promo asistent appek Ol1n: OpenClaw agent na Sparku navrhuje posty, schvaluje člověk v Telegramu; Go `promo-api` + osobní agent Šašek.

Rozdíl mezi plánem a skutečným stavem k **31. 12. 2026**, ověřeno proti hlavní větvi repa. Co z repa ověřit nejde, je označené „neověřeno“.

## Stav

- Stav: aktivní
- Poslední commit 2026-12-31

## Zbývá

- [ ] Šašek F3 pošta (blokuje ji: AiStack gateway a LiteLLM nesmí logovat těla požadavků), F4 triggery a hlídači, F5 web a App Store Connect (blokuje: vstupní podmínky strojů a sítě), F6 utahování šroubů, F7 Mini App a hlas (`Prompts/01-SASEK_PLAN.md` kap. 11; F0–F2 hotové, PR #42–#45)
- [ ] F0 měření zbývá: váha tlačítka [Přepni teď], bench `sasek` (30 českých zadání + 20 injection pokusů), `openclaw agent --json` z workeru, IMAP/SMTP ke schránkám, `webhand` spike na M2 (`Prompts/01-SASEK_PLAN.md:731-735`, neověřeno proti `docs/sasek-f0.md`)
- [ ] Otevřené otázky pro Olina: autonomie postů (a/b), venkovní prohlížeč, Telegram Premium, které schránky (`Prompts/01-SASEK_PLAN.md` „Zbývá“)
- [ ] Další zdroje: Discord, Fediverse (Mastodon/Lemmy přes Postiz), regionální komunity; část je neověřená, research se přerušil (`docs/COMMUNITY-SOURCES-PLAN.md` §9)
- [ ] Napojení Ol1n Passu: `projects.yaml` `pass` → `status: active`, hooks appek, import (`Pass/docs/PROMO_WIRING.md`)
- [ ] Šašek A0–A5 (fáze „A“ plánu): stav neověřen (`Prompts/01-SASEK_PLAN.md` §17–18)

## Údržba

Po milníku odškrtni hotové, doplň nové a oprav datum. Podrobnosti patří do plánů, tady je jen výtah.
