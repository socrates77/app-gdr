# Changelog

Tutte le modifiche rilevanti a questo progetto sono documentate in questo file.

Il formato è basato su [Keep a Changelog](https://keepachangelog.com/it-IT/1.1.0/)
e questo progetto adotta il [Semantic Versioning](https://semver.org/lang/it/).
Finché la versione è 0.y.z il progetto è in sviluppo iniziale: ogni fase
della roadmap porta una nuova versione minor.

## [Unreleased]

### Changed

- La versione in sviluppo è `0.4.0-dev`: inizia la Fase 4 (rifinitura).

## [0.3.0] - 2026-12-12

### Added

- `gdr --version` stampa la versione dell'app; host e client la scrivono nel
  log all'avvio. La versione si può impostare in compilazione con
  `-ldflags "-X main.version=..."`.
- Questo changelog e la numerazione delle versioni secondo il Semantic
  Versioning, con un tag git per ogni rilascio.
- Rilasci automatici: a ogni tag `vX.Y.Z` una GitHub Action su Linux esegue
  i controlli, costruisce l'eseguibile per macOS (universale, Intel e Apple
  Silicon) e quello per Windows (x86-64) e li pubblica in una GitHub Release
  con le note di questo changelog e le impronte SHA-256. Si può avviare anche
  a mano su un tag già esistente, con l'opzione di saltare i test.
- `internal/tools/makefat`: unisce gli eseguibili per Mac delle due
  architetture in uno universale (come `lipo`, ma anche su Linux).
- Connessione cifrata: l'host genera a ogni avvio un certificato di sessione
  e accetta solo WebSocket su TLS 1.3; all'avvio stampa l'impronta del
  certificato insieme al comando da dare ai giocatori.
- Opzione `--fp` per `--join`: l'impronta del certificato dell'host.
- Ingresso con invito: l'host firma ticket monouso (Ed25519, validi 10
  minuti, legati alla sessione e all'utente Discord); chi entra con un ticket
  riceve un token di sessione per rientrare dopo una disconnessione, valido
  24 ore dall'ultimo ingresso.
- Il nome del giocatore compare sul suo token.
- Opzione `--dev-name-join` per l'host: ammette i giocatori col solo nome,
  per le prove senza Discord.
- Link d'invito `gdr://join?addr=…&fp=…&ticket=…`: `gdr <link>` apre la
  partita provando tutti gli indirizzi dell'host in parallelo.
- `--register-scheme` e `--unregister-scheme`: associano i link `gdr://`
  all'eseguibile su Windows (registro dell'utente) e Linux (file `.desktop`).
- L'host apre da solo la porta sul router con UPnP, la rinnova mentre la
  partita è aperta e la richiude all'uscita; disattivabile con `--no-upnp`.
- Indirizzi per gli inviti: IPv6 globali, indirizzo pubblico (da UPnP o
  indicato con `--public host:porta`) e indirizzi della rete locale.
- Interfaccia `Bridge` per il servizio che fa entrare i giocatori: a ogni
  richiesta l'host risponde con un link
  d'invito con gli indirizzi correnti, l'impronta e un ticket nuovo.
- Bot Discord incorporato nell'host: pubblica la sessione con il bottone
  **Unisciti**, crea e alla fine cancella il canale vocale, manda a ogni
  giocatore in un messaggio privato il link d'invito da copiare. I giocatori
  nuovi entrano dopo l'approvazione del master (bottoni Approva e Rifiuta),
  che viene ricordata per le sessioni successive.
- `gdr --discord-setup`: chiede token del bot e ID di server, canale e
  master, li controlla con Discord e li salva. Guida in `docs/DISCORD.md`.
- Opzione `--dev-invites` per l'host: scrivendo nel terminale il nome di un
  giocatore si ottiene il suo link d'invito, per le prove senza Discord.
- Una seconda finestra dello stesso giocatore (nuovo invito o rientro)
  subentra alla prima, che si chiude; anche il rientro dopo una caduta di
  rete non deve più aspettare che l'host chiuda la connessione vecchia.

### Changed

- `--join` richiede `--fp`. Anche la finestra del master si collega al
  proprio server su TLS.
- Protocollo versione 2: l'`hello` porta un ticket, un token di sessione o
  un nome; il `welcome` porta nome e token di sessione; i token hanno il
  nome del proprietario; nuovi codici di rifiuto `bad_ticket` e
  `bad_session`.
- Senza `--dev-name-join` l'host non ammette più l'ingresso col solo nome.

### Fixed

- Test di integrazione sulla nebbia che a volte falliva: controllava lo stato
  del client prima che arrivassero tutti i messaggi.

### Security

- Pinning del certificato: il client accetta solo l'host con l'impronta
  attesa e smette di riprovare se il certificato è diverso. Nessuno sulla
  rete può leggere o alterare il traffico di gioco, né fingersi l'host.
- Limite di frequenza per connessione: oltre 20 messaggi al secondo (con
  raffiche fino a 40) i messaggi vengono scartati con il rifiuto
  `rate_limited`, e un client che insiste viene scollegato.
- Il token del bot sta nel portachiavi del sistema, mai su file né nei
  log; il bot non chiede intent privilegiati.
- Non si può più entrare al posto di un altro giocatore scrivendo il suo
  nome. Ticket e token di sessione non finiscono nei log; l'host conserva
  solo l'hash dei token di sessione.

## [0.2.0] - 2026-11-30

Fase 2 – nebbia di guerra.

### Added

- Nebbia di guerra calcolata sull'host: ogni giocatore vede solo ciò che
  vedono i suoi token (raggio di visione predefinito 12 caselle) e ricorda,
  scurite, le zone già esplorate; le caselle mai viste restano nere. Il
  client non riceve mai la mappa completa.
- Muri e porte sui bordi delle caselle; porte chiuse, aperte o chiuse a
  chiave. Un giocatore apre o chiude una porta con un clic, se ha un proprio
  token accanto; solo il master chiude a chiave o toglie la chiave
  (Maiusc+clic).
- Memoria delle porte: un giocatore vede le porte come le ha viste l'ultima
  volta, anche dopo essere rientrato.
- Strumenti del master: pennello che rivela zone a tutti i giocatori (R) o
  le richiude (X), PNG nascosti (N), nascondi e mostra un token (H), "vedi
  come giocatore" (V) che mostra la mappa esattamente come la riceve quel
  giocatore.
- Opzione "visione di gruppo" nel server (i giocatori condividono la vista;
  non ancora disponibile da riga di comando).
- Mappe in formato testuale con muri e porte tra le caselle.
- Mappa di prova 20×15 con cinque stanze, porte nei tre stati, un tavolo e
  alcune colonne.
- Protocollo: messaggi `vision_delta`, `reveal_chunks`, `entity_enter`,
  `entity_leave` e azioni `open_door`, `close_door`, `lock_door`,
  `reveal_cells`, `create_token`, `set_hidden`, `view_as`; nuovi codici di
  rifiuto `gm_only`, `no_door`, `locked`, `not_adjacent`, `same_state`,
  `unknown_player`.

### Changed

- Movimento: muri e porte chiuse non si attraversano; un passo in diagonale
  è possibile solo se sono liberi entrambi i percorsi a L. Un giocatore può
  muoversi solo verso caselle che ha già esplorato.
- Protocollo: ogni messaggio porta la versione della vista del destinatario
  invece della versione globale del mondo; le caselle viaggiano come tratti
  orizzontali `[x, y, n]`; i token hanno visione e flag "nascosto", che
  ricevono solo il master e il proprietario.
- La mappa di prova della Fase 1 è sostituita da quella a stanze.

### Removed

- Il filtro di visibilità configurabile della Fase 1 (`server.Config.Visible`),
  sostituito dalla nebbia.

### Security

- Ogni messaggio verso un giocatore è costruito dalla sua vista e ricontrollato
  contro la nebbia prima di partire; un messaggio che conterrebbe dati non
  visibili viene scartato e registrato nel log.
- I rifiuti non rivelano ciò che il giocatore non vede: stessa risposta per i
  token altrui e per quelli inesistenti, "movimento non possibile" se la
  destinazione è occupata da un token invisibile, azioni solo sulle porte già
  viste.

## [0.1.0] - 2026-11-29

Fase 1 – rete in LAN.

### Added

- Un solo eseguibile `gdr` con due modalità: `--host` avvia il server
  autoritativo e la finestra del master, `--join host:porta --name nome`
  collega un giocatore. Opzioni `--no-ui` e `--log`; all'avvio l'host stampa
  gli indirizzi LAN da comunicare ai giocatori.
- Mappa a griglia 20×15 con caselle bloccate; ogni giocatore che entra riceve
  un token vicino al punto di partenza.
- Movimento validato dall'host: 8 direzioni, ogni passo costa 1, le diagonali
  non tagliano gli spigoli, velocità di 6 caselle; il master muove tutti i
  token.
- Ruolo di master riservato alla finestra dell'host tramite una chiave
  casuale generata all'avvio.
- Protocollo JSON su WebSocket con conferme e rifiuti motivati, snapshot e
  keepalive.
- Riconnessione automatica del client; rientrando con lo stesso nome si
  ritrova il proprio token.
- Finestra di gioco: selezione e movimento con due clic, zoom con la rotella,
  pan col tasto destro, messaggi per rifiuti e disconnessioni.

[unreleased]: https://github.com/socrates77/app-gdr/compare/v0.3.0...HEAD
[0.3.0]: https://github.com/socrates77/app-gdr/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/socrates77/app-gdr/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/socrates77/app-gdr/releases/tag/v0.1.0
