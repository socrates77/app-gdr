# Architettura – App GdR in Go con Discord e nebbia di guerra

## Obiettivi e requisiti

Un solo eseguibile Go per PC: il master lo avvia in modalità host, i giocatori in modalità client. Discord fa da ponte (chi gioca, come ci si collega) e fornisce la voce; i dati di gioco viaggiano su una connessione diretta host↔client.

**Requisiti funzionali**

- Il master crea una sessione da Discord e invita i giocatori con un clic.
- Discord garantisce l'identità dei giocatori: niente account o password propri.
- Chat vocale gestita da Discord, in un canale dedicato alla sessione.
- Mappa a griglia con token, muri, porte e luci.
- Nebbia di guerra: il master vede tutto, ogni giocatore riceve solo ciò che i suoi personaggi vedono o hanno già esplorato.
- Ogni client ha una vista locale libera (zoom, pan, righello, note personali) che non tocca lo stato condiviso.

**Requisiti non funzionali**

- Server autoritativo: il client propone azioni, l'host le valida.
- Nessun dato nascosto lascia mai l'host: la nebbia non si aggira modificando il client.
- Nessun server centrale obbligatorio per l'MVP.
- Gioco a turni: latenza sotto i 200 ms è più che sufficiente; 2–8 giocatori per sessione.

## Panoramica dei componenti

Tre attori: Discord (identità, inviti, voce), l'app del master che contiene bot e server autoritativo, e le app dei giocatori che tengono solo uno stato filtrato.

```text
+--------------------------------- Discord ----------------------------------+
|  [API e gateway]        [Canale testo sessione]        [Canale vocale]      |
|  slash command,         bottone Unisciti, tiri         creato/chiuso dal bot|
+------|----------------------------|-------------------------------|---------+
       | gateway e REST             | link gdr:// in privato        | voce (client Discord)
       v                            v                               v
+---- App del master (host) ----+        +-------- App giocatore xN --------+
| [Bot Discord (Bridge)]        |        | [Client di rete]                 |
|  verifica giocatori, ticket   |        |  ticket, pinning, riconnessione  |
|            |                  |        |            |                     |
|            v                  |  WSS   |            v                     |
| [Server di gioco]  <==========|========|=> [Stato locale filtrato]        |
|  World completo, valida intent|        |  solo celle visibili/esplorate   |
|  Nebbia: Visible/Explored     |        |  solo token nel campo visivo     |
|            |                  |        |            |                     |
|            v                  |        |            v                     |
| [UI del master]               |        | [UI mappa]                       |
|  client locale con ruolo GM   |        |  zoom, pan, righello, note       |
+-------------------------------+        +----------------------------------+
WSS = WebSocket su TLS con certificato verificato (pinning).
```

Discord serve solo all'ingresso e alla voce; tutto lo stato di gioco viaggia sul collegamento WSS diretto, già filtrato dalla nebbia.

## Ruolo di Discord: bootstrap e voce

Scelta per l'MVP: un bot Discord scritto in Go e incorporato nell'app del master (opzione A). Il Social SDK (opzione B) resta una possibile evoluzione dietro la stessa interfaccia `Bridge`.

| | A – Bot Discord (discordgo) | B – Discord Social SDK |
| --- | --- | --- |
| Linguaggio | Go puro | SDK nativo C/C++, serve cgo |
| Identità giocatore | Discord firma l'interazione (clic sul bottone): l'ID utente arriva già verificato | Account linking OAuth2 dentro l'app |
| Scambio indirizzo host | Il bot risponde in privato (messaggio effimero) con un link `gdr://join?...` | Metadati della lobby + game invite |
| Voce | Canale vocale temporaneo creato dal bot, usato dal client Discord | Voce dentro l'app, nella lobby |
| Infrastruttura | Nessuna: il bot gira nel processo del master | Nessuna, ma serve approvazione Discord per le funzioni di comunicazione in produzione |
| Attrito iniziale | Il master crea una Discord Application e aggiunge il bot al suo server (una volta) | Integrazione C++ e build Windows con cgo |

L'app non tocca mai l'audio: con l'opzione A la voce resta nel client Discord, già aperto dai giocatori. Il bot crea un canale vocale per sessione e lo elimina a fine partita.

```go
type Bridge interface {
    CreateSession(ctx context.Context, cfg SessionConfig) (Session, error)
    Invites() <-chan JoinRequest // giocatore Discord verificato e ammesso che chiede di entrare
    SendTicket(ctx context.Context, req JoinRequest, link string) error
    Refuse(ctx context.Context, req JoinRequest, reason string) error // ora non può entrare
    VoiceChannel(s Session) (string, error)
    Close(ctx context.Context, s Session) error
}
```

Variante futura: spostare il bot su un piccolo servizio centrale. Elimina la configurazione del bot per ogni master e può fare anche da relay di rete.

## Flusso di avvio sessione

Un giocatore entra con due clic: il bottone su Discord e il link che riceve in privato.

1. Il master avvia l'app in modalità host: parte il server di gioco, viene aperta la porta (UPnP) e generato un certificato TLS di sessione.
2. Il bot incorporato pubblica nel canale scelto un messaggio "Sessione aperta" con bottone **Unisciti**, e crea il canale vocale della sessione.
3. Il giocatore clicca **Unisciti**. Discord recapita al bot un'interazione con l'ID utente già verificato.
4. Il bot controlla che l'utente sia nella lista dei giocatori (o lo mette in attesa di approvazione del master).
5. Il bot risponde con un messaggio effimero, visibile solo a lui, contenente il link `gdr://join?addr=...&ticket=...&fp=...` da copiare e il link al canale vocale.
   - `addr`: indirizzi candidati dell'host (IPv6, IP pubblico con porta mappata, IP LAN).
   - `ticket`: token firmato dall'host, monouso, scadenza 10 minuti, legato all'ID Discord.
   - `fp`: impronta SHA-256 del certificato dell'host, per il pinning.
6. Il giocatore apre il link (schema URI registrato all'installazione; Discord non rende cliccabili i link `gdr://`, vedi Fase 3) e l'app client prova gli indirizzi in parallelo e tiene il primo che risponde.
7. Il client presenta il ticket; l'host lo verifica, assegna il personaggio e invia la vista iniziale già filtrata dalla nebbia.
8. Il giocatore entra nel canale vocale da Discord. A fine sessione il bot chiude il canale e invalida i ticket.

Riconnessione: dopo il primo accesso l'host rilascia un token di sessione con durata più lunga, così un client caduto rientra senza ripassare da Discord.

## Rete e protocollo host–client

WebSocket su TLS verso l'host, con certificato autofirmato e impronta verificata dal client (pinning): niente CA, niente attacchi man-in-the-middle. Per un gioco a turni TCP basta; QUIC (quic-go) è un'alternativa se servirà più avanti.

**Raggiungibilità dell'host (NAT)**, in ordine di tentativo:

1. IPv6 diretto, quando entrambi lo hanno.
2. Port mapping automatico via UPnP / NAT-PMP sul router del master.
3. Port forwarding manuale (guida nelle impostazioni).
4. Stessa LAN.
5. Fallback futuro: relay centrale (insieme al bot centralizzato) o rete overlay tipo Tailscale (`tsnet`).

**Messaggi** (JSON per l'MVP, poi msgpack o Protobuf). Ogni messaggio ha `type`, `seq` e payload.

| Direzione | Messaggio | Contenuto |
| --- | --- | --- |
| C → H | `Hello` | ticket o token di sessione, versione protocollo (Fase 1: nome e, solo per la UI del master, chiave GM) |
| H → C | `Welcome` | ID giocatore, ruolo, personaggi controllati, snapshot iniziale filtrato |
| C → H | `Intent` | azione proposta: `MoveToken`, `OpenDoor`/`CloseDoor`, `RollDice`; per il master `LockDoor`, `RevealCells`, `CreateToken`, `SetHidden`, `ViewAs` |
| H → C | `Ack` / `Reject` | esito dell'intent, con motivo |
| H → C | `VisionDelta` | celle diventate visibili / non più visibili / esplorate |
| H → C | `RevealChunks` | porzioni di sfondo e muri appena scoperti |
| H → C | `EntityEnter` / `Update` / `Leave` | token che entrano, cambiano o escono dal campo visivo |
| H ↔ C | `Chat` / `Dice` | chat di gioco e tiri, anche inoltrabili su Discord dal bot |
| C → H | `SnapshotRequest` | richiesta di uno `Snapshot` completo (versione persa) |
| H → C | `Snapshot` | vista completa già filtrata: dimensioni, celle, token, versione |
| H ↔ C | `Ping` / `Pong` | keepalive e misura latenza |

Lo stato condiviso ha un numero di versione: se un client perde messaggi, chiede uno snapshot nuovo invece di riapplicare la storia.

**Fase 1 (implementata).** WebSocket in chiaro su `/ws`, busta JSON `{type, seq, payload}`; `Ack`/`Reject` rimandano con `ref` al `seq` dell'intent, `Reject` ha un `code` stabile e un `reason` leggibile. Dei messaggi sulle entità esiste solo `EntityUpdate` (`EntityEnter`/`Leave` arrivano con la nebbia). Ogni `EntityUpdate` porta la versione del mondo dopo la modifica: un salto fa chiedere uno `SnapshotRequest`.

- **Ruolo GM.** All'avvio l'host genera una chiave casuale (mai nei log) e la passa alla propria UI, che la presenta nell'`Hello` passando comunque dal WebSocket. Solo chi la presenta è GM; una chiave sbagliata è un rifiuto, non un ingresso come giocatore.
- **Identità.** Il nome: rientrando con lo stesso nome si ritrovano giocatore e token; due connessioni attive con lo stesso nome non sono ammesse. Dalla Fase 3 lo sostituiscono ticket e token di sessione (vedi sotto).
- **Unica uscita.** Tutti i messaggi verso un client passano da `server.send`, che chiama `viewFor`. Un tipo di messaggio non gestito esplicitamente in `viewFor` viene scartato.

**Fase 2 (implementata).** Arrivano `VisionDelta`, `RevealChunks`, `EntityEnter`/`Leave` e gli intent su porte e strumenti del master.

- **Vista per connessione.** Il server tiene, per ogni connessione, ciò che il suo client sa (caselle visibili ed esplorate, bordi, token). Dopo ogni modifica `sync` ricalcola la nebbia e manda solo la differenza tra ciò che il client sa e ciò che dovrebbe sapere. Il GM riceve la vista completa, oppure, in "vedi come", esattamente il flusso del giocatore scelto.
- **Versioni per vista.** Ogni messaggio di stato porta la versione della vista del destinatario, che cresce di uno a messaggio; lo `Snapshot` la reimposta. La versione globale del mondo non esce più: con la nebbia avrebbe fatto vedere salti a chi non riceve tutto.
- **Doppio filtro.** I messaggi sono costruiti dalla vista del destinatario; `viewFor` li ricontrolla comunque contro `internal/fog` (`checkLeak`) e scarta, registrandolo nel log, qualunque messaggio porterebbe a un giocatore caselle, bordi o token che non vede o non ricorda.
- **Aree a tratti.** Gli insiemi di caselle viaggiano come tratti orizzontali `[x, y, n]`, con limiti in decodifica (4096 caselle per tratto, 2²⁰ per messaggio).
- **Chunk.** I chunk da 16×16 sono per ora solo l'unità con cui `RevealChunks` raggruppa il terreno appena scoperto (caselle, caselle bloccate, bordi); le immagini di sfondo per chunk sono rimandate alla Fase 4. `RevealChunks` porta anche i bordi visibili che cambiano (una porta aperta o chiusa) e, in `Cleared`, quelli spariti o dimenticati.
- **Risposte che non rivelano.** Un giocatore muove solo verso caselle che ha esplorato e agisce solo su porte che conosce; muovere un token altrui o inesistente dà lo stesso rifiuto; una destinazione occupata da un token che non vede dà un generico "movimento non possibile". Il percorso è però calcolato sulla mappa vera (vedi `docs/PROGRESS.md`).

**Fase 3 (implementata).** Decisioni prese durante la fase:

- **TLS con pinning (implementato).** A ogni avvio l'host genera in `internal/netutil` una chiave ECDSA P-256 e un certificato autofirmato valido 30 giorni, e serve il WebSocket solo su TLS 1.3 (`wss://…/ws`). L'impronta `fp` è lo SHA-256 del certificato in forma DER, scritto in base64url senza padding (43 caratteri). Il client salta la verifica di catena e nome e accetta solo quell'impronta, confrontata in tempo costante a ogni handshake. Un'impronta diversa è un errore definitivo (`netutil.ErrPinMismatch`): il client non riprova. L'impronta non è un segreto e può comparire nei log. Anche la UI del master si collega in `wss://` sul loopback. Gli URL `ws://` in chiaro restano solo per i test dei package `server` e `client`. Fino all'arrivo dei link `gdr://`, il giocatore la passa a mano con `--join … --fp …`.
- **Ticket e token di sessione (implementati).** Protocollo versione 2. L'`Hello` porta esattamente una credenziale: `ticket`, `session`, oppure `name`. Il nome vale per la UI del master, sempre insieme alla chiave GM, o per i giocatori solo con l'opzione di sviluppo.
  - **Ticket.** È `payload.firma` in base64url. Il payload JSON contiene versione, ID di sessione, ID utente Discord, nome da mostrare, scadenza e un nonce casuale. La firma è Ed25519, con una chiave generata a ogni avvio dell'host: chiudere l'host invalida tutti i ticket. Il ticket vale 10 minuti ed è monouso: l'host ricorda i nonce usati fino alla loro scadenza e segna un ticket come usato solo se l'ingresso riesce, così un rifiuto temporaneo ("già collegato") lascia valido il ticket per il tentativo successivo. Il server espone `IssueTicket(userID, name)`, chiamabile da qualunque goroutine; il nome viene ripulito dai caratteri non stampabili e accorciato a 32 caratteri.
  - **Token di sessione.** Un ingresso con ticket riceve nel `Welcome` (`session_token`) un token casuale di 32 byte, che revoca il precedente dello stesso giocatore. L'host ne conserva solo lo SHA-256. Il client lo usa per rientrare dopo una disconnessione; al rientro il token non cambia e la sua scadenza si sposta a 24 ore dall'ultimo ingresso. Ticket e token non compaiono mai nei log.
  - **Identità.** Un giocatore è identificato dal suo ID Discord, oppure dal nome nell'ingresso di sviluppo. L'ID giocatore nel protocollo resta `p1`, `p2`, …: l'ID Discord non esce dall'host. Il nome viaggia nel `Welcome` e sui token (`Token.Name`), quindi solo con i token che il destinatario vede.
  - **Rifiuti.** Codici `bad_ticket` (non valido, scaduto o già usato, senza distinguere il motivo) e `bad_session`, entrambi definitivi per il client; `name_in_use` (giocatore già collegato) resta temporaneo.
- **Ingresso senza Discord.** L'ingresso col solo nome resta disponibile solo dietro un'opzione esplicita per lo sviluppo (`--dev-name-join` sull'host); il percorso normale è con ticket o token di sessione.
- **Ammissione dei giocatori.** Al primo **Unisciti** di un utente sconosciuto, il bot scrive nel canale "X chiede di entrare" con i bottoni Approva e Rifiuta, che solo il master può usare. Chi viene approvato resta nella lista dei giocatori per le sessioni successive.
- **Schema `gdr://` su macOS rimandato alla Fase 4.** Su Mac il link arriva come evento Cocoa e serve un pacchetto `.app` firmato. In Fase 3 lo schema si registra su Windows e Linux; su Mac si usa `gdr "gdr://…"` da terminale.
- **Link d'invito (implementato).** Il formato è `gdr://join?addr=…&addr=…&fp=…&ticket=…`, con da 1 a 8 indirizzi `host:porta`, l'impronta e il ticket; il link è lungo al massimo 4096 caratteri. `netutil.JoinLink` lo compone e lo valida. Il link contiene il ticket, quindi non va nei log e gli errori di lettura non lo ripetono. `gdr <link>` apre la partita: è il comando che il sistema esegue al clic. Il client prova tutti gli indirizzi in parallelo e tiene la prima connessione riuscita. Grazie al pinning, chi risponde è per forza l'host giusto. L'errore è definitivo solo se *tutti* gli indirizzi presentano un certificato sbagliato: uno solo potrebbe essere un'altra macchina della LAN.
- **Registrazione dello schema.** Avviene con `gdr --register-scheme`, che lega i link all'eseguibile da cui si lancia; `--unregister-scheme` la toglie.
  - **Windows:** tre chiavi in `HKCU\Software\Classes\gdr`, scritte con `reg.exe`, senza permessi di amministratore né dipendenze in più.
  - **Linux:** un file `gdr-link.desktop` nascosto in `~/.local/share/applications` e `xdg-mime default`.
  - **macOS:** l'opzione risponde che non è ancora disponibile.
- **Subentro al posto del socket locale.** Il documento prevedeva che una seconda istanza passasse il link alla prima tramite un socket locale. Decisione presa: niente socket. Ogni clic apre una finestra; sull'host, un ingresso con ticket o token di sessione di un giocatore già collegato *subentra* alla connessione vecchia. Quella connessione si chiude con il motivo WebSocket `replaced` (codice 1008) e il client vecchio si ferma con `ErrReplaced`, senza riprovare. Col solo nome (sviluppo) non si subentra e resta il rifiuto `name_in_use`. Il subentro risolve anche il rientro dopo una caduta di rete, che prima doveva aspettare che l'host si accorgesse della connessione morta.
- **Indirizzi e UPnP (implementati).** `netutil.Candidates` compone gli indirizzi per gli inviti, al massimo 8, senza doppioni, in quest'ordine:
  1. gli IPv6 globali della macchina (al massimo due, per via degli indirizzi temporanei);
  2. gli indirizzi pubblici: quello indicato a mano con `--public host:porta` (anche un nome DNS, per chi ha aperto la porta da sé) e quello aperto con UPnP;
  3. gli IPv4 della LAN.

  Sono esclusi loopback, link-local e IPv6 locali (ULA). Se l'host ascolta su un indirizzo preciso, il candidato è solo quello, più l'eventuale `--public`, e UPnP non parte. Altrimenti, in background, così la finestra del master non aspetta:
  - l'host cerca un router UPnP IGD con `goupnp` (WANIPConnection2, poi 1, poi WANPPPConnection1) per al massimo 10 secondi;
  - apre la stessa porta TCP verso l'IP locale con cui raggiunge il router, con una scadenza di un'ora rinnovata ogni mezz'ora; se il router accetta solo mappature permanenti, ne usa una permanente;
  - a fine sessione chiude la porta;
  - se l'indirizzo esterno del router non è pubblico (doppio NAT, CGNAT), richiude subito la porta e lo scrive nel log.

  UPnP si disattiva con `--no-upnp`. NAT-PMP non c'è: `goupnp` fa solo UPnP e servirebbe un'altra libreria. Lo valuteremo se qualche router lo richiede. Gli indirizzi correnti sono in `hostAddrs`, leggibile da altre goroutine.
- **Bridge e inviti (implementati).** L'interfaccia `Bridge` è in `internal/bridge`, come sopra; rispetto alla prima stesura `SendTicket` e `Close` ricevono un `context.Context` ed è stato aggiunto `Refuse`, per dire al giocatore che ora non può entrare. L'ammissione dei giocatori sconosciuti (Approva/Rifiuta e lista salvata) sta dentro l'implementazione: `Invites` consegna solo chi può entrare. `bridge.Run` apre la sessione e serve le richieste una alla volta: per ognuna crea un link con gli indirizzi correnti (`hostAddrs`), l'impronta e un ticket nuovo legato all'ID utente, e lo manda con `SendTicket`. Se l'host non ha ancora indirizzi risponde con `Refuse` e un motivo leggibile; il link non va mai nei log. All'uscita chiude la sessione. Per le prove senza Discord c'è `bridge.Console`, attiva con `--dev-invites` sull'host: legge un nome per riga dal terminale e stampa il link. L'ID utente è derivato dal nome (`console-…`, mai numerico come un ID Discord), così lo stesso nome ritrova il proprio giocatore.
- **Token del bot (implementato).** Il comando `gdr --discord-setup` chiede il token da terminale senza mostrarlo (`golang.org/x/term`) e lo salva nel portachiavi di sistema (`go-keyring`). Chiede poi gli ID di server, canale di testo e master, li controlla con Discord (token valido, canale di testo del server, master membro del server) e li salva. Rilanciato, Invio tiene i valori salvati.
- **Bot Discord (implementato).** `internal/bridge/discordbot`, con `discordgo` e il solo intent non privilegiato `Guilds`. La guida per creare applicazione e bot è in `docs/DISCORD.md`.
  - **Configurazione.** `discord.json` nella cartella di configurazione dell'utente (`os.UserConfigDir()/gdr`), scritto in modo atomico con permessi 0600: server, canale, ID del master e giocatori approvati (ID Discord, nome, data). Niente segreti nel file. Se manca, l'host parte lo stesso e lo scrive nel log.
  - **Master.** È l'ID utente configurato: solo lui può premere Approva e Rifiuta. Anche lui può premere Unisciti, per provare.
  - **Sessione.** All'avvio dell'host il bot crea un canale vocale nella stessa categoria del canale di testo (senza permesso Gestisci canali si gioca senza voce) e pubblica "Sessione aperta" con il bottone **Unisciti**. Ogni bottone porta un tag casuale della sessione: i bottoni delle sessioni vecchie rispondono "sessione chiusa". All'uscita il bot toglie il bottone e cancella il canale vocale.
  - **Ingresso.** Un giocatore approvato che preme Unisciti riceve subito una risposta effimera rimandata; poi l'host crea il ticket e il bot sostituisce la risposta con il link. Uno nuovo fa comparire nel canale "X chiede di entrare" con Approva e Rifiuta, che menziona solo il master. Chi viene rifiutato non può richiedere fino alla sessione successiva. Fra due richieste dello stesso utente devono passare 10 secondi.
  - **Concorrenza.** Le interazioni passano dal gestore del gateway a un canale e le elabora un solo loop, che possiede la lista dei giocatori. `SendTicket` e `Refuse` rispondono all'interazione indicata in `JoinRequest.Ref` (ID applicazione e token dell'interazione) senza toccare quello stato.
  - **Segreti.** Il token dell'interazione è nell'URL delle richieste a Discord: gli errori di rete vengono ripuliti dall'URL prima di arrivare al log.
- **Limiti di frequenza (implementati).** Ogni connessione ha un secchio di gettoni nel suo `readLoop`, senza stato condiviso: 20 messaggi al secondo in media, raffiche fino a 40 (`Config.RateLimit` e `RateBurst`). Un messaggio oltre il limite non arriva al loop del mondo. Ne arriva solo il `seq`, per un `Reject` con codice `rate_limited`. Dopo più di 40 messaggi scartati di fila il WebSocket si chiude con il motivo `rate_limited` (codice 1008); il client può rientrare, con le sue attese crescenti. La UI manda un intent per clic, il pennello uno solo al rilascio: nell'uso normale il limite non si raggiunge. Mancano ancora limiti per indirizzo sui tentativi di connessione, che il bot Discord già filtra con 10 secondi tra due richieste dello stesso utente.
- **Link da copiare.** Discord rende cliccabili solo i link `http(s)` e i bottoni-link accettano solo `http`, `https` e `discord`. Il link `gdr://` arriva quindi in un blocco di codice da copiare, con le istruzioni: Win+R su Windows, `xdg-open` su Linux, `gdr "…"` da Terminale su macOS. Decisione presa: niente pagine di rimando via http, che mostrerebbero il ticket in chiaro o un avviso per il certificato autofirmato. In Fase 4 arriva nell'app un campo "incolla invito".

## Modello mappa e nebbia di guerra

La nebbia si calcola solo sull'host e filtra ciò che viene spedito: il client non riceve mai la mappa completa, quindi non può svelarla.

**Mappa sull'host (`World`)**

- Griglia quadrata (esagonale in seguito), celle da 5 ft.
- Sfondo diviso in chunk da 16×16 celle, ognuno con la sua immagine.
- Muri e porte come segmenti sui bordi delle celle (porta: aperta/chiusa/chiusa a chiave).
- Luci con raggio; zone buie dove serve scurovisione.
- Token con proprietario, velocità, visione (raggio, scurovisione), flag nascosto.
- Movimento: 8 direzioni, ogni passo costa 1; muri e porte non aperte sui bordi non si attraversano; un passo in diagonale è lecito solo se sono liberi entrambi i percorsi a L (caselle e bordi), così non si tagliano spigoli né di caselle bloccate né di muri. Gli altri token non bloccano il passaggio, solo la destinazione. Il GM muove tutti i token ma rispetta la velocità.
- Porte: un giocatore apre o chiude una porta non chiusa a chiave solo con un proprio token in una delle due caselle accanto; solo il GM chiude a chiave o toglie la chiave.
- Mappe in formato testuale a risoluzione doppia (`world.ParseMap`): caselle nelle posizioni dispari, bordi tra di loro.
- Oggetti solo-master: PNG nascosti (Fase 2); note e trappole rimandate alla Fase 4.

**Calcolo della visibilità**

- Per ogni giocatore: unione del campo visivo dei suoi token (shadowcasting, bloccato dai muri, dalle porte non aperte e dalle caselle bloccate), intersecato con le zone illuminate. In Fase 2 è tutto illuminato: luci e scurovisione arrivano in Fase 4.
- Shadowcasting simmetrico (se A vede B, B vede A) su una griglia fine con 4 punti per lato di casella: i muri sottili sono spessi un quarto di casella e il vano di una porta aperta è largo tre quarti. Una griglia doppia (2 punti) faceva delle porte delle feritoie da cui si vedeva solo la fila dritta. Raggio di visione circolare con soglia `dx²+dy² ≤ r²+r`; raggio predefinito 12.
- Una casella bloccata è vista se lo è un suo lato privo di muri: la faccia di un muro dice che lì c'è un muro, non cosa c'è dietro.
- Opzione "visione di gruppo": i giocatori condividono la vista.
- Rivelazione manuale del master: pennello che apre o richiude aree, utile per mappe senza muri. Le caselle rivelate sono visibili a tutti i giocatori; richiudendole spariscono anche dalla memoria (chi le vede con un token continua a vederle).
- Ricalcolo quando cambia qualcosa che conta: movimento di un token, porta, rivelazione manuale, token creato o nascosto, ingresso di un giocatore.
- Ogni giocatore ha due bitset, `Visible` (ora) ed `Explored` (memoria), e la memoria dei bordi nell'ultimo stato visto; tutto sta in `internal/fog`, per giocatore, così sopravvive ai rientri.

**Cosa riceve ciascuno**

| Elemento | Master | Giocatore, cella visibile | Giocatore, cella esplorata | Giocatore, mai vista |
| --- | --- | --- | --- | --- |
| Sfondo | tutto | sì | sì, scurito | no |
| Muri e porte | tutti | sì, stato attuale | ultimo stato visto | no |
| Token | tutti | sì, tranne i nascosti | no (opzionale: "ultimo visto") | no |
| Note e trappole | tutte | no | no | no |

I propri token il giocatore li vede sempre. Visione e flag "nascosto" di un token li ricevono solo il master e il proprietario.

**Vista locale del client**

Il client tiene una copia locale con solo ciò che ha ricevuto e la disegna in tre toni (visibile, esplorato, nero). Zoom, pan, righello, griglia e note personali vivono solo sul client e si salvano in locale. Il master ha in più "vedi come giocatore X", che applica lo stesso filtro alla sua vista. Le caselle mai viste non risultano bloccate: il client non sa cosa c'è.

## Struttura del progetto Go e librerie

Un solo modulo e un solo binario; la UI del master si collega al server locale come un client con ruolo GM, così il codice di rete si collauda sempre. Versione minima di Go: 1.25, richiesta da Ebitengine v2.10.

```text
gdr/
  cmd/gdr/            main: flag --host / --join, gestione schema gdr://
  internal/bridge/    interfaccia Bridge
    discordbot/       implementazione con discordgo
  internal/server/    hub delle connessioni, sessioni, validazione intent
  internal/client/    connessione, stato locale, riconnessione
  internal/proto/     tipi dei messaggi e codifica
  internal/world/     mappa, token, muri, luci, regole di movimento
  internal/fog/       shadowcasting, bitset Visible/Explored, calcolo delta
  internal/ui/        rendering mappa e pannelli
  internal/store/     salvataggio campagne e mappe
  internal/netutil/   UPnP, indirizzi candidati, certificati e pinning
  internal/integration/ solo test: host e client veri su rete in memoria
```

| Area | Libreria | Note |
| --- | --- | --- |
| Bot Discord | `github.com/bwmarrin/discordgo` | slash command, bottoni, canali vocali |
| Rendering mappa | `github.com/hajimehoshi/ebiten/v2` | 2D, Windows/macOS/Linux |
| UI a pannelli | `github.com/ebitenui/ebitenui` | oppure Gio, se si preferisce una UI più classica; non usata in Fase 1 |
| WebSocket | `github.com/coder/websocket` | contesti, zero dipendenze |
| UPnP / NAT-PMP | `github.com/huin/goupnp` | apertura porta automatica |
| Persistenza | `modernc.org/sqlite` | SQLite in Go puro, niente cgo |
| Segreti | `github.com/zalando/go-keyring` | token del bot nel portachiavi di sistema |
| Terminale | `golang.org/x/term` | lettura del token del bot senza mostrarlo |
| Ticket firmati | `crypto/ed25519` (stdlib) | firma e verifica dei ticket |

Rilasci: a ogni tag `vX.Y.Z` (Semantic Versioning) una GitHub Action su un runner Linux esegue i controlli (con le librerie X11/OpenGL che servono a compilare Ebitengine su Linux) e costruisce gli eseguibili per macOS e Windows senza cgo: Ebitengine li supporta entrambi tramite `purego`. Le due versioni per Mac (arm64 e x86-64) si uniscono in un eseguibile universale con `internal/tools/makefat`, che scrive lo stesso formato di `lipo -create` usando solo la libreria standard. Poi l'action crea la GitHub Release con le note di `CHANGELOG.md`. Usa solo le action ufficiali `actions/checkout` e `actions/setup-go`, fissate a un commit, e la CLI `gh` del runner. Gli eseguibili non sono firmati: firma e notarizzazione (e il pacchetto `.app` che serve allo schema `gdr://` su macOS) restano da fare.

Schema URI: `gdr --register-scheme` registra `gdr://` (registro di Windows, `.desktop` su Linux; `Info.plist` su macOS dalla Fase 4, insieme al pacchetto `.app` firmato). Se l'app è già aperta, il clic apre una seconda finestra che subentra alla prima (vedi Fase 3).

## Sicurezza, rischi e roadmap

**Sicurezza**

- Ticket monouso firmati Ed25519, legati a ID Discord e sessione, scadenza breve.
- Pinning del certificato: il client accetta solo l'impronta ricevuta da Discord.
- Ogni intent è validato sull'host (proprietà del token, distanza, muri); limiti di frequenza per connessione.
- Token del bot mai nel codice né in chiaro su disco.

| Rischio | Impatto | Mitigazione |
| --- | --- | --- |
| Host dietro NAT rigido / CGNAT | giocatori non si collegano | IPv6, UPnP, guida al port forwarding; relay centrale in fase 4 |
| Configurazione del bot per ogni master | attrito iniziale | procedura guidata nell'app; bot centrale in fase 4 |
| Mappe grandi | caricamento lento | chunk inviati solo quando scoperti, cache sul client |
| Limiti di frequenza dell'API Discord | bot rallentato | Discord usato solo per bootstrap e voce, mai per lo stato di gioco |
| Approvazione Social SDK | ritardo dell'opzione B | B resta opzionale dietro `Bridge` |

**Roadmap**

1. **Fase 1 – rete in LAN:** host e client, mappa a griglia, token, movimento autoritativo, connessione manuale con indirizzo.
2. **Fase 2 – nebbia (completata):** muri e porte, shadowcasting, Visible/Explored, chunk, rivelazione manuale, "vedi come giocatore", PNG nascosti.
3. **Fase 3 – Discord (completata):** bot incorporato, bottone Unisciti, ticket, schema `gdr://`, canale vocale, UPnP.
4. **Fase 4 – rifinitura:** luci e scurovisione, immagini di sfondo per chunk, note e trappole del master, tiri inoltrati su Discord, salvataggi di campagna, relay o bot centrale, valutazione Social SDK.

**Fonti**

- [Discord Social SDK – Communication features](https://docs.discord.com/developers/discord-social-sdk/core-concepts/communication-features)
- [Discord Social SDK – Managing lobbies](https://docs.discord.com/developers/discord-social-sdk/development-guides/managing-lobbies)
- [Discord Social SDK – Managing voice chat](https://docs.discord.com/developers/discord-social-sdk/development-guides/managing-voice-chat)
- [DiscordGo](https://github.com/bwmarrin/discordgo)
