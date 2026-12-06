# CLAUDE.md – Progetto GdR (Go + Discord + nebbia di guerra)

App desktop in Go per giocare di ruolo con mappe interattive. Il master fa da host, i giocatori si collegano come client. Discord serve solo per l'ingresso (bootstrap) e la voce.

**Il riferimento per il design è `docs/ARCHITECTURE.md`. Leggilo prima di ogni compito.** Se una scelta tecnica si discosta dal documento, fermati e chiedi prima di procedere. Se la modifica viene approvata, aggiorna anche il documento.

## Regole non negoziabili

- **Server autoritativo.** Il client invia solo `Intent`. Lo stato lo cambia esclusivamente l'host, dopo averlo validato.
- **Nessun dato nascosto esce dall'host.** Tutto ciò che va a un giocatore passa dal filtro di visibilità (`internal/fog`). Ogni nuovo messaggio H→C deve avere un test che dimostri che non trapelano celle, token o oggetti non visibili.
- **Un solo binario** (`cmd/gdr`), con le modalità `--host` e `--join`. La UI del master si collega al server locale come client con ruolo GM: niente scorciatoie che saltano la rete.
- **Discord non trasporta mai lo stato di gioco.** Lo usa solo `internal/bridge`.
- **Nessun segreto nel codice o nei log**: niente token del bot, niente ticket.

## Convenzioni Go

- Go 1.23 o successivo, un solo modulo: `module gdr` (rinominalo se serve).
- Codice di dominio in `internal/`. I package `world`, `fog` e `proto` non importano nulla di rete, UI o Discord: devono restare logica pura e testabile.
- Errori con `fmt.Errorf("...: %w", err)`. Niente `panic` fuori da `main`.
- Concorrenza: lo stato del `World` lo possiede una sola goroutine (il loop del server); gli altri comunicano via canali. Niente mutex sparsi.
- Ogni chiamata di rete o bloccante riceve un `context.Context`.
- Log con `log/slog`.
- Dipendenze: solo quelle elencate in `docs/ARCHITECTURE.md`. Per aggiungerne altre, chiedi prima.

## Prima di ogni commit

```sh
gofmt -l .        # non deve stampare nulla
go vet ./...
go test ./...     # con -race per server/ e client/
```

## Modo di lavorare

- Una fase della roadmap alla volta; dentro la fase, passi piccoli con un commit ciascuno.
- **Non si lavora su `main`.** Ogni passo ha il suo feature branch, creato da `main` aggiornato e chiamato `fase<N>/<descrizione-breve>` (es. `fase1/progress-md`). Niente commit diretti su `main`: ci si arriva solo con il merge del branch, dopo l'ok dell'utente e con i controlli di "Prima di ogni commit" passati.
- **Pubblicazione senza pull request.** Il merge si fa in locale con `git merge --no-ff <branch>` su `main`; poi si pubblicano su `origin` sia `main` sia il feature branch (`git push origin main <branch>`).
- Scrivi i test insieme al codice: test di tabella per `world` e `fog`, test di integrazione host+client in memoria per `server` e `client`.
- A fine fase aggiorna `docs/PROGRESS.md` con: cosa è stato fatto, come provarlo a mano, cosa resta aperto.
- Messaggi di commit e commenti in italiano; identificatori Go in inglese.
- Tieni aggiornato un file CHANGELOG.md costruito secondo gli esempi forniti in questo sito https://keepachangelog.com/it-IT/1.1.0/
- Per le versioni utilizza li standard SemVer https://semver.org/lang/it/
