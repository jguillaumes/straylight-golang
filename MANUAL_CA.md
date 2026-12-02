# Manual d'usuari de `straightlight-scan`

Versió del document: 1.0  
Versió del programari: 0.1.0  
Idioma: Català

---

## Taula de continguts

1. [Introducció](#1-introducció)
2. [Requisits i instal·lació](#2-requisits-i-installació)
3. [Compilació](#3-compilació)
4. [Ús bàsic](#4-ús-bàsic)
5. [Opcions de la línia d'ordres](#5-opcions-de-la-línia-dordres)
6. [Formats de fitxer acceptats](#6-formats-de-fitxer-acceptats)
7. [Interpretació dels resultats](#7-interpretació-dels-resultats)
8. [Llista de rebuig](#8-llista-de-rebuig)
9. [Visualitzacions PNG](#9-visualitzacions-png)
10. [Com funciona l'algorisme de detecció](#10-com-funciona-lalgorisme-de-detecció)
11. [Ajust de paràmetres](#11-ajust-de-paràmetres)
12. [Exemples d'ús](#12-exemples-dús)
13. [Codis de sortida](#13-codis-de-sortida)
14. [Resolució de problemes](#14-resolució-de-problemes)

---

## 1. Introducció

`straightlight-scan` és una eina de línia d'ordres que analitza seqüències de
fotogrames d'astrofotografia OSC (*one-shot colour*) en cerca de contaminació
per llum paràsita de color vermell/taronja adherida als marges del fotograma.

### Casos d'ús típics

- Analitzar una sessió d'imatges abans de l'apilament per descartar fotogrames
  contaminats per contaminació lumínica (p. ex. pas d'un vehicle, interrupció de
  l'obturador mentre hi havia llum de la llanterna).
- Generar automàticament una llista de rebuig compatible amb **Siril** per
  excloure els fotogrames afectats del procés d'integració.
- Visualitzar quins fotogrames d'una sessió llarga presenten contaminació i en
  quina franja temporal es concentra.

### Tipus de contaminació detectada

L'eina detecta dos tipus de problemes:

| Tipus | Descripció |
|---|---|
| **Llum paràsita per color** | Excés de brillantor en el canal vermell respecte al blau, adherit a un marge del fotograma |
| **Elevació de lluminositat** | Augment de la lluminositat general al marge, independentment del color (p. ex. llum lunar, albedo terrestre) |

---

## 2. Requisits i instal·lació

### Dependències del sistema

| Dependència | Versió mínima | Funció |
|---|---|---|
| Go | ≥ 1.22 | Compilació |
| cfitsio | qualsevol recent (provat 4.6.3) | Lectura de fitxers FITS |
| libraw | ≥ 0.20 | Lectura de fitxers raw de càmera |

### macOS (Homebrew)

```bash
brew install cfitsio libraw
```

### Debian / Ubuntu

```bash
sudo apt-get install libcfitsio-dev libraw-dev
```

---

## 3. Compilació

```bash
git clone https://github.com/jguillaumes/straightlight-go
cd straightlight-go
go build ./cmd/straightlight-scan/
```

Això produeix el binari `straightlight-scan` al directori actual. Podeu
copiar-lo a qualsevol directori del vostre `PATH`:

```bash
sudo cp straightlight-scan /usr/local/bin/
```

---

## 4. Ús bàsic

```
straightlight-scan [opcions] FITXER_O_DIR [FITXER_O_DIR ...]
```

Cada argument posicional pot ser:

- Un **fitxer FITS** (extensions `.fits`, `.fit`, `.fts`) o un **fitxer raw de
  càmera** (`.cr2`, `.cr3`, `.nef`, `.arw`, `.raf`, `.orf`, `.rw2`, `.dng`),
  insensible a majúscules/minúscules.
- Una **ruta sense extensió** — l'eina prova d'afegir les extensions anteriors
  en ordre i utilitza el primer fitxer que existeixi.
- Un **directori** — cerca fitxers FITS amb el patró `--pattern` (per defecte
  `*.fits`) i sempre recull tots els fitxers raw per extensió. La cerca no és
  recursiva.

### Exemple mínim

```bash
# Escanejar un directori i mostrar el resum
straightlight-scan ~/Pictures/NGC2264/frames/
```

Sortida típica:

```
STRAY LIGHT   /home/user/Pictures/NGC2264/frames/img-0428.fits
  ~ edge=top-right     area=27.7%  persist=sustained  bbox=(0,1255)–(1089,1927)
clean         /home/user/Pictures/NGC2264/frames/img-0001.fits
clean         /home/user/Pictures/NGC2264/frames/img-0002.fits
...

466 file(s) scanned — 51 with stray light (51 sustained, 0 isolated), 0 error(s).
```

---

## 5. Opcions de la línia d'ordres

### Opcions de cerca de fitxers

| Opció | Valor per defecte | Descripció |
|---|---|---|
| `--pattern` | `*.fits` | Patró glob per cercar fitxers FITS en un directori |

### Opcions de detecció

Aquests paràmetres controlen la sensibilitat de l'algorisme. Els valors per
defecte funcionen correctament per a la majoria de càmeres; ajusteu-los només
si obteniu falsos positius o falsos negatius. Consulteu la [secció 11](#11-ajust-de-paràmetres) per a guia d'ajust.

| Opció | Valor per defecte | Descripció |
|---|---|---|
| `--ratio` | `2.0` | Ràtio R/B mínim (relatiu al fons del fotograma) perquè un píxel es classifiqui com a vermell/taronja |
| `--min-brightness` | `0.05` | Brillantor R normalitzada mínima |
| `--min-blob` | `0.005` | Àrea mínima del bloc com a fracció del fotograma |
| `--min-red-density` | `0.002` | Densitat mínima de píxels vermells dins d'un bloc |
| `--edge-margin` | `5` | Distància en píxels des del marge per considerar un bloc com a adherit al marge |
| `--closing-radius` | `20` | Radi de dilatació en píxels |
| `--min-run` | `3` | Nombre mínim de fotogrames consecutius detectats per etiquetar-los com a *sustained* (sostingut) |
| `--elev-strip` | `0.01` | Mida de la franja de mostreig per al detector d'elevació, com a fracció de la dimensió del fotograma (`0` = desactivar el detector) |
| `--elev-threshold` | `0.04` | Elevació de brillantor mínima per sobre del centre del fotograma per activar el detector d'elevació (4%) |

### Opcions de sortida de text

| Opció | Valor per defecte | Descripció |
|---|---|---|
| `--quiet` | — | Suprimeix les línies de fotogrames nets al report |
| `--reject` | — | Escriu la llista de rebuig en aquesta ruta (`-` = sortida estàndard) |
| `--reject-format` | `paths` | Format de la llista: `paths` = rutes absolutes · `siril` = noms de fitxer sense ruta |

### Opcions de visualització

| Opció | Valor per defecte | Descripció |
|---|---|---|
| `--visualize` | — | Desa un panell PNG per cada fotograma detectat |
| `--visualize-clean` | — | Desa un PNG en escala de grisos per cada fotograma net |
| `--plot` | — | Desa un PNG de línia de temps que cobreix tots els fotogrames escanejats |
| `--viz-dir` | — | Directori de sortida per als fitxers PNG |

---

## 6. Formats de fitxer acceptats

### Fitxers FITS

S'accepten dues disposicions, detectades automàticament a partir de la
capçalera `NAXIS`:

**NAXIS=2 — Mosaic Bayer en cru**

Matriu 2D de forma `(H, W)`, típicament `uint16`. El patró Bayer es llegeix
de la capçalera `BAYERPAT`. Si és absent o no reconegut, s'utilitza RGGB per
defecte. Patrons suportats: **RGGB**, **GRBG**, **GBRG**, **BGGR**.

**NAXIS=3 — Cub RGB debayeritzat**

Matriu 3D de forma `(3, H, W)` seguint la convenció Siril/PixInsight: pla 0 = R,
pla 1 = G, pla 2 = B.

### Fitxers raw de càmera

| Fabricant | Format | Extensions |
|---|---|---|
| Canon | CR2, CR3 | `.cr2`, `.cr3` |
| Nikon | NEF | `.nef` |
| Sony | ARW | `.arw` |
| Fujifilm | RAF | `.raf` |
| Olympus / OM System | ORF | `.orf` |
| Panasonic | RW2 | `.rw2` |
| Adobe | DNG | `.dng` |

> **Nota**: el suport per a Nikon NEF és implementat però no ha estat validat
> amb maquinari real. Els formats Canon CR2/CR3 estan validats.

---

## 7. Interpretació dels resultats

### Format del report

Cada fotograma produeix una línia de sortida:

**Fotograma amb llum paràsita per color:**
```
STRAY LIGHT   /ruta/al/img-0428.fits
  ~ edge=top-right     area=27.7%  persist=sustained  bbox=(0,1255)–(1089,1927)
```

**Fotograma amb elevació de lluminositat:**
```
STRAY LIGHT   /ruta/al/img-0400.fits
  ~ edge=top-right     elev=+5.3%  persist=sustained
```

**Fotograma net:**
```
clean         /ruta/al/img-0001.fits
```

### Camps del report

| Camp | Descripció |
|---|---|
| `STRAY LIGHT` / `clean` | Estat de detecció |
| Símbol de persistència | `~` = sostingut · `·` = aïllat · ` ` = desconegut |
| `edge=` | Marge del fotograma on s'ha detectat la contaminació |
| `area=` | Percentatge de l'àrea del fotograma coberta pel bloc (només blocs de color) |
| `elev=` | Excés de brillantor per sobre del centre del fotograma (només blocs d'elevació) |
| `persist=` | Tipus de persistència: `sustained`, `isolated` o `unknown` |
| `bbox=` | Quadre delimitador del bloc en coordenades del pla R, format `(fila_min,col_min)–(fila_max,col_max)` |

### Valors del camp `edge`

| Valor | Significat |
|---|---|
| `top` | Marge superior |
| `bottom` | Marge inferior |
| `left` | Marge esquerre |
| `right` | Marge dret |
| `top-left` | Cantonada superior esquerra |
| `top-right` | Cantonada superior dreta |
| `bottom-left` | Cantonada inferior esquerra |
| `bottom-right` | Cantonada inferior dreta |

### Tipus de persistència

| Valor | Significat |
|---|---|
| `sustained` | El fotograma forma part d'una seqüència de ≥ `--min-run` fotogrames consecutius contaminats |
| `isolated` | Fotograma contaminat aïllat (< `--min-run` consecutius) |
| `unknown` | Fotograma net (sense blocs) |

Els fotogrames **sostinguts** solen correspondre a una font de llum paràsita
que va romandre activa durant diverses exposicions (p. ex. llum d'un edifici,
Alba o crepuscle). Els **aïllats** solen correspondre a esdeveniments puntuals
(llum de llanterna, pas d'un vehicle).

### Línia de resum

Al final del report s'imprimeix sempre:

```
466 file(s) scanned — 51 with stray light (51 sustained, 0 isolated), 0 error(s).
```

---

## 8. Llista de rebuig

Quan s'especifica `--reject`, l'eina escriu els fitxers contaminats en un
fitxer de text, un per línia. Només s'inclouen fotogrames detectats; els nets
s'ometen.

### Format `paths` (per defecte)

```
/data/NGC2264/img-0428.fits
/data/NGC2264/img-0429.fits
```

Rutes absolutes. Útil per a scripts que treballen directament amb fitxers del
sistema.

### Format `siril`

```
img-0428.fits
img-0429.fits
```

Només el nom del fitxer, sense ruta. Útil per a la llista de rebuig de Siril.

### Escriure a la sortida estàndard

```bash
straightlight-scan --reject - --reject-format siril ~/frames/
```

Usant `-` com a ruta, la llista s'imprimeix per la sortida estàndard en lloc
d'un fitxer. Útil per encadenar amb altres eines:

```bash
straightlight-scan --reject - ~/frames/ | wc -l
```

---

## 9. Visualitzacions PNG

### Panell per fotograma (`--visualize`)

Per cada fotograma contaminat, es crea un fitxer PNG amb el nom
`<nom_base>_straylight.png`.

El panell té **una fila per bloc detectat**, i cada fila conté dos subpanells:

- **Panell esquerre — fotograma complet**: imatge en escala de grisos amb la
  màscara de detecció superposada en color semitransparent.
- **Panell dret — ampliació**: retall centrat en el quadre delimitador del
  bloc, ampliat amb un marge de 60 píxels.

El color de la màscara indica el tipus de persistència:

| Persistència | Color de la màscara |
|---|---|
| `sustained` | Vermell |
| `isolated` | Taronja |
| `unknown` | Groc |

### PNG de fotograma net (`--visualize-clean`)

Per cada fotograma net es crea un fitxer `<nom_base>_clean.png` amb el
fotograma complet en escala de grisos i una etiqueta verda "clean".

### Línia de temps (`--plot`)

Crea `straylight_timeline.png` al directori de sortida. El gràfic mostra:

- **Ombrejat de fons** per als intervals de fotogrames sostinguts.
- **Línia de passos** grisa que representa l'àrea contaminada (%) per cada
  fotograma.
- **Punts de dispersió** de color per cada fotograma detectat; el color indica
  el marge dominant.
- **Llegenda** amb un color per marge i un altre per "sustained run".

### Directori de sortida (`--viz-dir`)

```
Si --viz-dir és especificat:
    s'utilitza aquell directori (es crea si no existeix)
En cas contrari, si --visualize, --visualize-clean o --plot és actiu:
    s'utilitza el directori del primer argument posicional
En cas contrari:
    cada panell es desa al costat del fitxer FITS/raw corresponent
```

---

## 10. Com funciona l'algorisme de detecció

### Pipeline de detecció per color

1. **Lectura del fitxer** — Es llegeix el pla R i el pla B del fitxer FITS o
   raw. Per als mosaics Bayer, els plans s'extreuen a la meitat de resolució.
   Les files es giren verticalment perquè la fila 0 correspongui al marge
   superior de la imatge visualitzada.

2. **Normalització robusta del pla R** — Es calculen els percentils 1 i 99 del
   pla R. Cada píxel es normalitza en el rang `[0, 1]`. Això evita que les
   estrelles brillants o píxels calents dominin l'escala.

3. **Balanç de color de fons** — Es calcula la **mediana** de la ràtio R/B de
   tots els píxels del fotograma (`bg_ratio`). Això compensa la resposta
   espectral nativa del sensor, que varia entre models i configuracions de
   guany.

4. **Màscara de píxels vermells/taronges** — Un píxel es classifica com a
   vermell/taronja si compleix **les dues** condicions:
   - La seva brillantor R normalitzada ≥ `--min-brightness`
   - La seva ràtio R/B dividida per `bg_ratio` ≥ `--ratio`

5. **Dilatació morfològica** — La màscara binària es dilata amb un filtre de
   caixa separat (dos passos 1D per sumes de prefix, O(h·w)). Això tanca els
   buits entre píxels vermells propers.

6. **Etiquetatge de components connexos** — S'aplica un algorisme de
   components connexes 4-connexes amb union-find i compressió de camins per
   identificar els blocs individuals.

7. **Filtratge de components** — Tres portes:
   - **Àrea mínima**: l'àrea dilatada ha de superar `--min-blob` com a fracció
     del fotograma.
   - **Densitat mínima de vermell**: la fracció de píxels veritablement vermells
     dins del bloc ha de superar `--min-red-density`.
   - **Adhesió al marge**: el quadre delimitador del bloc ha de tocar o
     aproximar-se a un dels marges del fotograma (dins `--edge-margin` píxels).

### Detector d'elevació de lluminositat

Aquest detector funciona de manera **independent** del pipeline de color i
detecta la contaminació neutral (p. ex. llum lunar, crepuscle) *abans* que es
manifesti com a cap de color.

Per a cada fotograma, es mostregen 8 zones quadrades (4 cantonades + 4 punts
mitjos dels marges), cada una de mida `elev_strip × elev_strip` del fotograma.
La zona s'activa si la seva lluminanació mitjana supera el centre del fotograma
en un factor ≥ `--elev-threshold`.

### Anotació de persistència

Després d'escanejar tots els fitxers, es classifiquen per nom de fitxer
(ordre lexicogràfic) i s'identifiquen les seqüències consecutives de fotogrames
contaminats. Una seqüència de longitud ≥ `--min-run` es etiqueta com a
`sustained`; les seqüències més curtes com a `isolated`.

### Paral·lelisme

El processament es realitza en paral·lel (un goroutine per nucli de CPU). Els
resultats s'ordenen per nom de fitxer *després* del processament, assegurant
un ordre determinista per a l'anotació de persistència.

---

## 11. Ajust de paràmetres

### Quan ajustar

Els valors per defecte estan calibrats per a fotocàmeres OSC típiques (ZWO
ASI585MC, Canon DSLR, Vespera). Si observeu **falsos positius** (fotogrames
nets marcats com a contaminats) o **falsos negatius** (contaminació evident
no detectada), és possible que necessiteu ajustar algun paràmetre.

### `--ratio`

Controla quant més vermell ha de ser un píxel respecte al fons del fotograma.
El valor per defecte (2.0) significa "el doble de vermell que el cel de fons".

- **Augmenteu** si obteniu falsos positius en imatges netes de nebuloseses
  vermelles (p. ex. H-alpha) o camps estel·lars amb moltes estrelles vermelles.
- **Reduïu** si la contaminació no es detecta tot i ser visible.

### `--min-brightness`

Exclou les regions fosques. Augmenteu-lo si es detecten falsos positius en
zones molt fosques del fotograma.

### `--min-blob`

Àrea mínima. Augmenteu-lo per ignorar petits punts de contaminació (p. ex.
reflexos d'òptica). Reduïu-lo si la contaminació és reduïda però significativa.

### `--min-red-density`

Detecta i descarta clústers de píxels calents que, un cop dilatats, semblen
grans blocs però amb molt poca densitat interna de vermell real. No sol
caldre ajustar-lo.

### `--min-run`

Nombre mínim de fotogrames consecutius per etiquetar una seqüència com a
sostinguda. Reduïu-lo a `1` si voleu que tots els fotogrames detectats
s'etiquetin com a sostinguts sense excepció.

### `--elev-strip` i `--elev-threshold`

Controlen el detector d'elevació de lluminositat:

- **`--elev-strip 0`** desactiva completament el detector d'elevació. Útil si
  teniu molts falsos positius deguts a gradients de fons legítims.
- **Augmenteu `--elev-threshold`** (p. ex. a `0.10`) si el detector d'elevació
  produeix falsos positius en sessions amb gradients de fons moderats.

---

## 12. Exemples d'ús

### Escaneig bàsic d'un directori

```bash
straightlight-scan ~/Pictures/NGC2264/frames/
```

### Escaneig silenciós (nomes mostrar contaminats)

```bash
straightlight-scan --quiet ~/Pictures/NGC2264/frames/
```

### Generar llista de rebuig per Siril

```bash
straightlight-scan --quiet \
    --reject rebuig.txt \
    --reject-format siril \
    ~/Pictures/NGC2264/frames/
```

### Escaneig amb visualitzacions i línia de temps

```bash
straightlight-scan \
    --visualize \
    --plot \
    --viz-dir ~/Pictures/NGC2264/viz/ \
    ~/Pictures/NGC2264/frames/
```

### Escaneig de fitxers raw de càmera

```bash
straightlight-scan --quiet \
    --reject rebuig.txt \
    ~/Pictures/NGC2264/raw/
```

L'eina recull automàticament tots els fitxers `.cr2`, `.cr3`, `.nef`, `.arw`,
`.raf`, `.orf`, `.rw2` i `.dng` del directori.

### Escaneig de fitxers individuals

```bash
straightlight-scan img-0428.fits img-0429.fits img-0430.cr2
```

### Reduir la sensibilitat per evitar falsos positius

```bash
straightlight-scan --ratio 3.0 --min-blob 0.01 ~/Pictures/frames/
```

### Desactivar el detector d'elevació

```bash
straightlight-scan --elev-strip 0 ~/Pictures/frames/
```

### Combinació avançada: rebuig per stdout + recompte

```bash
straightlight-scan --quiet --reject - ~/Pictures/frames/ | wc -l
```

---

## 13. Codis de sortida

| Codi | Significat |
|---|---|
| `0` | Èxit, sense errors de lectura |
| `1` | No s'han trobat fitxers suportats |
| `2` | Un o més fitxers han donat error de lectura |

Els errors de lectura individuals s'imprimeixen a la sortida d'error estàndard
(stderr) en el format:

```
ERROR  /ruta/al/fitxer.fits: <missatge d'error>
```

---

## 14. Resolució de problemes

### No es detecta res en un directori amb fitxers FITS

Comproveu el patró de nom. Per defecte s'utilitza `*.fits`; si els vostres
fitxers tenen extensió `.fit` o `.fts`, useu:

```bash
straightlight-scan --pattern "*.fit" ~/frames/
```

### Falsos positius en nebuloseses d'emissió (H-alpha, SII)

Les nebuloseses de gas ionitzat (p. ex. nebulosa de roseta, NGC 2264) emeten
molta llum vermella. Si les fotografies contenen regions d'emissió extenses,
l'eina pot detectar-les com a llum paràsita. Augmenteu `--ratio`:

```bash
straightlight-scan --ratio 4.0 ~/Pictures/emission_nebula/
```

### Falsos positius per sensor amb desequilibri R/B elevat

A partir de la versió 0.1.0, l'eina compensa automàticament el desequilibri
natiu del sensor calculant el ràtio de fons del fotograma (`bg_ratio`). Si
encara teniu falsos positius, el valor de `bg_ratio` pot estar contaminat per
la pròpia llum paràsita. En aquest cas, augmenteu lleugerament `--ratio`.

### Error de compilació: `cfitsio` no trobat

Assegureu-vos que `cfitsio` està instal·lat i visible per al compilador C.
En macOS amb Homebrew ARM (Apple Silicon):

```bash
brew install cfitsio
# Les biblioteques es troben a /opt/homebrew/lib/
```

En Linux, instal·leu `libcfitsio-dev` amb el gestor de paquets de la
distribució i assegureu-vos que el directori de capçaleres és accessible:

```bash
sudo apt-get install libcfitsio-dev
```

### Error de compilació: `libraw` no trobat

```bash
# macOS
brew install libraw

# Debian / Ubuntu
sudo apt-get install libraw-dev
```

### La línia de temps no es genera

Comproveu que `--viz-dir` és un directori existent o que l'eina té permisos
d'escriptura en el directori del primer argument. Si `--viz-dir` no s'especifica,
la línia de temps es desa al directori del primer argument posicional.

### Els fitxers NEF de Nikon no es detecten correctament

El suport per a NEF és implementat però no ha estat validat amb maquinari real.
Si troubeu problemes, obriu un issue al repositori del projecte indicant el
model de càmera i adjuntant un fitxer NEF d'exemple.
