# Manual de usuario de `straightlight-scan`

Versión del documento: 1.0  
Versión del software: 0.1.0  
Idioma: Castellano

---

## Tabla de contenidos

1. [Introducción](#1-introducción)
2. [Requisitos e instalación](#2-requisitos-e-instalación)
3. [Compilación](#3-compilación)
4. [Uso básico](#4-uso-básico)
5. [Opciones de la línea de órdenes](#5-opciones-de-la-línea-de-órdenes)
6. [Formatos de archivo aceptados](#6-formatos-de-archivo-aceptados)
7. [Interpretación de los resultados](#7-interpretación-de-los-resultados)
8. [Lista de rechazo](#8-lista-de-rechazo)
9. [Visualizaciones PNG](#9-visualizaciones-png)
10. [Cómo funciona el algoritmo de detección](#10-cómo-funciona-el-algoritmo-de-detección)
11. [Ajuste de parámetros](#11-ajuste-de-parámetros)
12. [Ejemplos de uso](#12-ejemplos-de-uso)
13. [Códigos de salida](#13-códigos-de-salida)
14. [Resolución de problemas](#14-resolución-de-problemas)

---

## 1. Introducción

`straightlight-scan` es una herramienta de línea de órdenes que analiza
secuencias de fotogramas de astrofotografía OSC (*one-shot colour*) en busca
de contaminación por luz parásita de color rojo/naranja adherida a los márgenes
del fotograma.

### Casos de uso típicos

- Analizar una sesión de imágenes antes del apilado para descartar fotogramas
  contaminados por contaminación lumínica (p. ej. paso de un vehículo,
  apertura accidental del obturador con luz encendida).
- Generar automáticamente una lista de rechazo compatible con **Siril** para
  excluir los fotogramas afectados del proceso de integración.
- Visualizar qué fotogramas de una sesión larga presentan contaminación y en
  qué franja temporal se concentra.

### Tipos de contaminación detectada

La herramienta detecta dos tipos de problemas:

| Tipo | Descripción |
|---|---|
| **Luz parásita por color** | Exceso de brillo en el canal rojo respecto al azul, adherido a un margen del fotograma |
| **Elevación de luminosidad** | Aumento del brillo general en el margen, independientemente del color (p. ej. luz lunar, albedo terrestre) |

---

## 2. Requisitos e instalación

### Dependencias del sistema

| Dependencia | Versión mínima | Función |
|---|---|---|
| Go | ≥ 1.22 | Compilación |
| cfitsio | cualquier versión reciente (probado 4.6.3) | Lectura de archivos FITS |
| libraw | ≥ 0.20 | Lectura de archivos raw de cámara |

### macOS (Homebrew)

```bash
brew install cfitsio libraw
```

### Debian / Ubuntu

```bash
sudo apt-get install libcfitsio-dev libraw-dev
```

---

## 3. Compilación

```bash
git clone https://github.com/jguillaumes/straightlight-go
cd straightlight-go
go build ./cmd/straightlight-scan/
```

Esto produce el binario `straightlight-scan` en el directorio actual. Puede
copiarlo a cualquier directorio de su `PATH`:

```bash
sudo cp straightlight-scan /usr/local/bin/
```

---

## 4. Uso básico

```
straightlight-scan [opciones] ARCHIVO_O_DIR [ARCHIVO_O_DIR ...]
```

Cada argumento posicional puede ser:

- Un **archivo FITS** (extensiones `.fits`, `.fit`, `.fts`) o un **archivo raw
  de cámara** (`.cr2`, `.cr3`, `.nef`, `.arw`, `.raf`, `.orf`, `.rw2`, `.dng`),
  sin distinción entre mayúsculas y minúsculas.
- Una **ruta sin extensión** — la herramienta prueba a añadir las extensiones
  anteriores en orden y utiliza el primer archivo que exista.
- Un **directorio** — busca archivos FITS con el patrón `--pattern` (por
  defecto `*.fits`) y siempre recoge todos los archivos raw por extensión.
  La búsqueda no es recursiva.

### Ejemplo mínimo

```bash
# Escanear un directorio y mostrar el resumen
straightlight-scan ~/Pictures/NGC2264/frames/
```

Salida típica:

```
STRAY LIGHT   /home/user/Pictures/NGC2264/frames/img-0428.fits
  ~ edge=top-right     area=27.7%  persist=sustained  bbox=(0,1255)–(1089,1927)
clean         /home/user/Pictures/NGC2264/frames/img-0001.fits
clean         /home/user/Pictures/NGC2264/frames/img-0002.fits
...

466 file(s) scanned — 51 with stray light (51 sustained, 0 isolated), 0 error(s).
```

---

## 5. Opciones de la línea de órdenes

### Opciones de búsqueda de archivos

| Opción | Valor por defecto | Descripción |
|---|---|---|
| `--pattern` | `*.fits` | Patrón glob para buscar archivos FITS en un directorio |

### Opciones de detección

Estos parámetros controlan la sensibilidad del algoritmo. Los valores por
defecto funcionan correctamente para la mayoría de cámaras; ajústelos solo
si obtiene falsos positivos o falsos negativos. Consulte la [sección 11](#11-ajuste-de-parámetros) para una guía de ajuste.

| Opción | Valor por defecto | Descripción |
|---|---|---|
| `--ratio` | `2.0` | Ratio R/B mínimo (relativo al fondo del fotograma) para que un píxel se clasifique como rojo/naranja |
| `--min-brightness` | `0.05` | Brillo R normalizado mínimo |
| `--min-blob` | `0.005` | Área mínima del bloque como fracción del fotograma |
| `--min-red-density` | `0.002` | Densidad mínima de píxeles rojos dentro de un bloque |
| `--edge-margin` | `5` | Distancia en píxeles desde el borde para considerar un bloque como adherido al margen |
| `--closing-radius` | `20` | Radio de dilatación en píxeles |
| `--min-run` | `3` | Número mínimo de fotogramas consecutivos detectados para etiquetarlos como *sustained* (sostenido) |
| `--elev-strip` | `0.01` | Tamaño de la franja de muestreo para el detector de elevación, como fracción de la dimensión del fotograma (`0` = desactivar el detector) |
| `--elev-threshold` | `0.04` | Elevación de brillo mínima por encima del centro del fotograma para activar el detector de elevación (4%) |

### Opciones de salida de texto

| Opción | Valor por defecto | Descripción |
|---|---|---|
| `--quiet` | — | Suprime las líneas de fotogramas limpios en el informe |
| `--reject` | — | Escribe la lista de rechazo en esta ruta (`-` = salida estándar) |
| `--reject-format` | `paths` | Formato de la lista: `paths` = rutas absolutas · `siril` = nombres de archivo sin ruta |

### Opciones de visualización

| Opción | Valor por defecto | Descripción |
|---|---|---|
| `--visualize` | — | Guarda un panel PNG por cada fotograma detectado |
| `--visualize-clean` | — | Guarda un PNG en escala de grises por cada fotograma limpio |
| `--plot` | — | Guarda un PNG de línea de tiempo que cubre todos los fotogramas escaneados |
| `--viz-dir` | — | Directorio de salida para los archivos PNG |

---

## 6. Formatos de archivo aceptados

### Archivos FITS

Se aceptan dos disposiciones, detectadas automáticamente a partir de la
cabecera `NAXIS`:

**NAXIS=2 — Mosaico Bayer en crudo**

Matriz 2D de forma `(H, W)`, típicamente `uint16`. El patrón Bayer se lee
de la cabecera `BAYERPAT`. Si está ausente o no es reconocido, se usa RGGB
por defecto. Patrones soportados: **RGGB**, **GRBG**, **GBRG**, **BGGR**.

**NAXIS=3 — Cubo RGB debayerizado**

Matriz 3D de forma `(3, H, W)` siguiendo la convención Siril/PixInsight:
plano 0 = R, plano 1 = G, plano 2 = B.

### Archivos raw de cámara

| Fabricante | Formato | Extensiones |
|---|---|---|
| Canon | CR2, CR3 | `.cr2`, `.cr3` |
| Nikon | NEF | `.nef` |
| Sony | ARW | `.arw` |
| Fujifilm | RAF | `.raf` |
| Olympus / OM System | ORF | `.orf` |
| Panasonic | RW2 | `.rw2` |
| Adobe | DNG | `.dng` |

> **Nota**: el soporte para Nikon NEF está implementado pero no ha sido
> validado con hardware real. Los formatos Canon CR2/CR3 están validados.

---

## 7. Interpretación de los resultados

### Formato del informe

Cada fotograma produce una línea de salida:

**Fotograma con luz parásita por color:**
```
STRAY LIGHT   /ruta/al/img-0428.fits
  ~ edge=top-right     area=27.7%  persist=sustained  bbox=(0,1255)–(1089,1927)
```

**Fotograma con elevación de luminosidad:**
```
STRAY LIGHT   /ruta/al/img-0400.fits
  ~ edge=top-right     elev=+5.3%  persist=sustained
```

**Fotograma limpio:**
```
clean         /ruta/al/img-0001.fits
```

### Campos del informe

| Campo | Descripción |
|---|---|
| `STRAY LIGHT` / `clean` | Estado de detección |
| Símbolo de persistencia | `~` = sostenido · `·` = aislado · ` ` = desconocido |
| `edge=` | Margen del fotograma donde se ha detectado la contaminación |
| `area=` | Porcentaje del área del fotograma cubierta por el bloque (solo bloques de color) |
| `elev=` | Exceso de brillo por encima del centro del fotograma (solo bloques de elevación) |
| `persist=` | Tipo de persistencia: `sustained`, `isolated` o `unknown` |
| `bbox=` | Cuadro delimitador del bloque en coordenadas del plano R, formato `(fila_min,col_min)–(fila_max,col_max)` |

### Valores del campo `edge`

| Valor | Significado |
|---|---|
| `top` | Margen superior |
| `bottom` | Margen inferior |
| `left` | Margen izquierdo |
| `right` | Margen derecho |
| `top-left` | Esquina superior izquierda |
| `top-right` | Esquina superior derecha |
| `bottom-left` | Esquina inferior izquierda |
| `bottom-right` | Esquina inferior derecha |

### Tipos de persistencia

| Valor | Significado |
|---|---|
| `sustained` | El fotograma forma parte de una secuencia de ≥ `--min-run` fotogramas consecutivos contaminados |
| `isolated` | Fotograma contaminado aislado (< `--min-run` consecutivos) |
| `unknown` | Fotograma limpio (sin bloques) |

Los fotogramas **sostenidos** suelen corresponder a una fuente de luz parásita
que permaneció activa durante varias exposiciones (p. ej. luz de un edificio,
alba o crepúsculo). Los **aislados** suelen corresponder a eventos puntuales
(luz de linterna, paso de un vehículo).

### Línea de resumen

Al final del informe se imprime siempre:

```
466 file(s) scanned — 51 with stray light (51 sustained, 0 isolated), 0 error(s).
```

---

## 8. Lista de rechazo

Cuando se especifica `--reject`, la herramienta escribe los archivos
contaminados en un archivo de texto, uno por línea. Solo se incluyen fotogramas
detectados; los limpios se omiten.

### Formato `paths` (por defecto)

```
/data/NGC2264/img-0428.fits
/data/NGC2264/img-0429.fits
```

Rutas absolutas. Útil para scripts que trabajan directamente con archivos del
sistema.

### Formato `siril`

```
img-0428.fits
img-0429.fits
```

Solo el nombre del archivo, sin ruta. Útil para la lista de rechazo de Siril.

### Escribir en la salida estándar

```bash
straightlight-scan --reject - --reject-format siril ~/frames/
```

Usando `-` como ruta, la lista se imprime por la salida estándar en lugar de
un archivo. Útil para encadenar con otras herramientas:

```bash
straightlight-scan --reject - ~/frames/ | wc -l
```

---

## 9. Visualizaciones PNG

### Panel por fotograma (`--visualize`)

Por cada fotograma contaminado se crea un archivo PNG con el nombre
`<nombre_base>_straylight.png`.

El panel tiene **una fila por bloque detectado**, y cada fila contiene dos
subpaneles:

- **Panel izquierdo — fotograma completo**: imagen en escala de grises con la
  máscara de detección superpuesta en color semitransparente.
- **Panel derecho — ampliación**: recorte centrado en el cuadro delimitador del
  bloque, ampliado con un margen de 60 píxeles.

El color de la máscara indica el tipo de persistencia:

| Persistencia | Color de la máscara |
|---|---|
| `sustained` | Rojo |
| `isolated` | Naranja |
| `unknown` | Amarillo |

### PNG de fotograma limpio (`--visualize-clean`)

Por cada fotograma limpio se crea un archivo `<nombre_base>_clean.png` con el
fotograma completo en escala de grises y una etiqueta verde "clean".

### Línea de tiempo (`--plot`)

Crea `straylight_timeline.png` en el directorio de salida. El gráfico muestra:

- **Sombreado de fondo** para los intervalos de fotogramas sostenidos.
- **Línea de escalones** gris que representa el área contaminada (%) por cada
  fotograma.
- **Puntos de dispersión** de color por cada fotograma detectado; el color
  indica el margen dominante.
- **Leyenda** con un color por margen y otro para "sustained run".

### Directorio de salida (`--viz-dir`)

```
Si --viz-dir está especificado:
    se usa ese directorio (se crea si no existe)
En caso contrario, si --visualize, --visualize-clean o --plot está activo:
    se usa el directorio del primer argumento posicional
En caso contrario:
    cada panel se guarda junto al archivo FITS/raw correspondiente
```

---

## 10. Cómo funciona el algoritmo de detección

### Pipeline de detección por color

1. **Lectura del archivo** — Se leen el plano R y el plano B del archivo FITS
   o raw. Para los mosaicos Bayer, los planos se extraen a la mitad de
   resolución. Las filas se invierten verticalmente para que la fila 0
   corresponda al margen superior de la imagen visualizada.

2. **Normalización robusta del plano R** — Se calculan los percentiles 1 y 99
   del plano R. Cada píxel se normaliza en el rango `[0, 1]`. Esto evita que
   las estrellas brillantes o píxeles calientes dominen la escala.

3. **Balance de color de fondo** — Se calcula la **mediana** del ratio R/B de
   todos los píxeles del fotograma (`bg_ratio`). Esto compensa la respuesta
   espectral nativa del sensor, que varía entre modelos y configuraciones de
   ganancia.

4. **Máscara de píxeles rojos/naranjas** — Un píxel se clasifica como
   rojo/naranja si cumple **las dos** condiciones:
   - Su brillo R normalizado ≥ `--min-brightness`
   - Su ratio R/B dividido por `bg_ratio` ≥ `--ratio`

5. **Dilatación morfológica** — La máscara binaria se dilata con un filtro de
   caja separable (dos pasadas 1D mediante sumas de prefijo, O(h·w)). Esto
   cierra los huecos entre píxeles rojos cercanos.

6. **Etiquetado de componentes conexas** — Se aplica un algoritmo de
   componentes conexas 4-conexas con union-find y compresión de caminos para
   identificar los bloques individuales.

7. **Filtrado de componentes** — Tres puertas:
   - **Área mínima**: el área dilatada debe superar `--min-blob` como fracción
     del fotograma.
   - **Densidad mínima de rojo**: la fracción de píxeles genuinamente rojos
     dentro del bloque debe superar `--min-red-density`.
   - **Adhesión al margen**: el cuadro delimitador del bloque debe tocar o
     aproximarse a uno de los márgenes del fotograma (dentro de `--edge-margin`
     píxeles).

### Detector de elevación de luminosidad

Este detector funciona de manera **independiente** del pipeline de color y
detecta la contaminación neutral (p. ej. luz lunar, crepúsculo) *antes* de
que se manifieste como dominante de color.

Para cada fotograma se muestrean 8 zonas cuadradas (4 esquinas + 4 puntos
medios de los márgenes), cada una de tamaño `elev_strip × elev_strip` del
fotograma. La zona se activa si su luminancia media supera el centro del
fotograma en un factor ≥ `--elev-threshold`.

### Anotación de persistencia

Tras escanear todos los archivos, se clasifican por nombre de archivo (orden
lexicográfico) y se identifican las secuencias consecutivas de fotogramas
contaminados. Una secuencia de longitud ≥ `--min-run` se etiqueta como
`sustained`; las secuencias más cortas como `isolated`.

### Paralelismo

El procesamiento se realiza en paralelo (una goroutine por núcleo de CPU).
Los resultados se ordenan por nombre de archivo *después* del procesamiento,
asegurando un orden determinista para la anotación de persistencia.

---

## 11. Ajuste de parámetros

### Cuándo ajustar

Los valores por defecto están calibrados para cámaras OSC típicas (ZWO
ASI585MC, Canon DSLR, Vespera). Si observa **falsos positivos** (fotogramas
limpios marcados como contaminados) o **falsos negativos** (contaminación
evidente no detectada), es posible que necesite ajustar algún parámetro.

### `--ratio`

Controla cuánto más rojo debe ser un píxel respecto al fondo del fotograma.
El valor por defecto (2.0) significa "el doble de rojo que el cielo de fondo".

- **Aumente** si obtiene falsos positivos en imágenes limpias de nebulosas
  rojas (p. ej. H-alpha) o campos estelares con muchas estrellas rojas.
- **Reduzca** si la contaminación no se detecta a pesar de ser visible.

### `--min-brightness`

Excluye las regiones oscuras. Auméntelo si se detectan falsos positivos en
zonas muy oscuras del fotograma.

### `--min-blob`

Área mínima. Auméntelo para ignorar pequeñas manchas de contaminación (p. ej.
reflejos de óptica). Redúzcalo si la contaminación es reducida pero
significativa.

### `--min-red-density`

Detecta y descarta clústeres de píxeles calientes que, una vez dilatados,
parecen grandes bloques pero con muy poca densidad interna de rojo real. No
suele ser necesario ajustarlo.

### `--min-run`

Número mínimo de fotogramas consecutivos para etiquetar una secuencia como
sostenida. Redúzcalo a `1` si desea que todos los fotogramas detectados se
etiqueten como sostenidos sin excepción.

### `--elev-strip` y `--elev-threshold`

Controlan el detector de elevación de luminosidad:

- **`--elev-strip 0`** desactiva completamente el detector de elevación. Útil
  si tiene muchos falsos positivos debidos a gradientes de fondo legítimos.
- **Aumente `--elev-threshold`** (p. ej. a `0.10`) si el detector de elevación
  produce falsos positivos en sesiones con gradientes de fondo moderados.

---

## 12. Ejemplos de uso

### Escaneo básico de un directorio

```bash
straightlight-scan ~/Pictures/NGC2264/frames/
```

### Escaneo silencioso (mostrar solo contaminados)

```bash
straightlight-scan --quiet ~/Pictures/NGC2264/frames/
```

### Generar lista de rechazo para Siril

```bash
straightlight-scan --quiet \
    --reject rechazo.txt \
    --reject-format siril \
    ~/Pictures/NGC2264/frames/
```

### Escaneo con visualizaciones y línea de tiempo

```bash
straightlight-scan \
    --visualize \
    --plot \
    --viz-dir ~/Pictures/NGC2264/viz/ \
    ~/Pictures/NGC2264/frames/
```

### Escaneo de archivos raw de cámara

```bash
straightlight-scan --quiet \
    --reject rechazo.txt \
    ~/Pictures/NGC2264/raw/
```

La herramienta recoge automáticamente todos los archivos `.cr2`, `.cr3`,
`.nef`, `.arw`, `.raf`, `.orf`, `.rw2` y `.dng` del directorio.

### Escaneo de archivos individuales

```bash
straightlight-scan img-0428.fits img-0429.fits img-0430.cr2
```

### Reducir la sensibilidad para evitar falsos positivos

```bash
straightlight-scan --ratio 3.0 --min-blob 0.01 ~/Pictures/frames/
```

### Desactivar el detector de elevación

```bash
straightlight-scan --elev-strip 0 ~/Pictures/frames/
```

### Combinación avanzada: rechazo por stdout + recuento

```bash
straightlight-scan --quiet --reject - ~/Pictures/frames/ | wc -l
```

---

## 13. Códigos de salida

| Código | Significado |
|---|---|
| `0` | Éxito, sin errores de lectura |
| `1` | No se han encontrado archivos soportados |
| `2` | Uno o más archivos han producido un error de lectura |

Los errores de lectura individuales se imprimen en la salida de error estándar
(stderr) con el formato:

```
ERROR  /ruta/al/archivo.fits: <mensaje de error>
```

---

## 14. Resolución de problemas

### No se detecta nada en un directorio con archivos FITS

Compruebe el patrón de nombre. Por defecto se usa `*.fits`; si sus archivos
tienen extensión `.fit` o `.fts`, use:

```bash
straightlight-scan --pattern "*.fit" ~/frames/
```

### Falsos positivos en nebulosas de emisión (H-alpha, SII)

Las nebulosas de gas ionizado (p. ej. nebulosa de la Roseta, NGC 2264) emiten
mucha luz roja. Si las fotografías contienen regiones de emisión extensas, la
herramienta puede detectarlas como luz parásita. Aumente `--ratio`:

```bash
straightlight-scan --ratio 4.0 ~/Pictures/emission_nebula/
```

### Falsos positivos por sensor con desequilibrio R/B elevado

A partir de la versión 0.1.0, la herramienta compensa automáticamente el
desequilibrio nativo del sensor calculando el ratio de fondo del fotograma
(`bg_ratio`). Si sigue obteniendo falsos positivos, el valor de `bg_ratio`
puede estar contaminado por la propia luz parásita. En ese caso, aumente
ligeramente `--ratio`.

### Error de compilación: `cfitsio` no encontrado

Asegúrese de que `cfitsio` está instalado y es visible para el compilador C.
En macOS con Homebrew ARM (Apple Silicon):

```bash
brew install cfitsio
# Las bibliotecas se encuentran en /opt/homebrew/lib/
```

En Linux, instale `libcfitsio-dev` con el gestor de paquetes de la distribución
y asegúrese de que el directorio de cabeceras es accesible:

```bash
sudo apt-get install libcfitsio-dev
```

### Error de compilación: `libraw` no encontrado

```bash
# macOS
brew install libraw

# Debian / Ubuntu
sudo apt-get install libraw-dev
```

### La línea de tiempo no se genera

Compruebe que `--viz-dir` es un directorio existente o que la herramienta
tiene permisos de escritura en el directorio del primer argumento. Si
`--viz-dir` no se especifica, la línea de tiempo se guarda en el directorio
del primer argumento posicional.

### Los archivos NEF de Nikon no se detectan correctamente

El soporte para NEF está implementado pero no ha sido validado con hardware
real. Si encuentra problemas, abra un issue en el repositorio del proyecto
indicando el modelo de cámara y adjuntando un archivo NEF de ejemplo.
