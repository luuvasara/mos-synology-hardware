package syno

import "strconv"

// Badges lists the disks that sit in a bay, for MOS's own pages. Both units
// number their bays from 1, so the label names the unit: "DS 3", "DX 3".
func (s Synology) Badges() []Badge {
	r := s.Report()
	var out []Badge
	for _, u := range r.Units {
		label, enclosure, help := "DS ", "DS2415+ main unit", helpMain
		if u.ID == "expansion" {
			label, enclosure, help = "DX ", "DX1215 expansion unit", helpExpansion
		}
		for _, b := range u.Bays {
			if b.Disk == nil {
				continue
			}
			serial, id := s.Host.identity(b.Disk.Device)
			out = append(out, Badge{Serial: serial, ID: id, Bay: label + strconv.Itoa(b.Number), Enclosure: enclosure, Confirmed: true, Help: help})
		}
	}
	return out
}

var helpMain = map[string]string{
	"en":    "Read from the SATA controller and port the disk answers on. DS is the DS2415+ itself; the bays run left to right, then down.",
	"de":    "Abgelesen an SATA-Controller und Anschluss, an denen die Platte antwortet. DS ist die DS2415+ selbst; die Schächte zählen von links nach rechts, dann nach unten.",
	"es":    "Leído del controlador SATA y el puerto en los que responde el disco. DS es la propia DS2415+; las bahías van de izquierda a derecha y luego hacia abajo.",
	"fr":    "Lu d'après le contrôleur SATA et le port sur lesquels le disque répond. DS est le DS2415+ lui-même ; les baies vont de gauche à droite, puis vers le bas.",
	"vi":    "Đọc từ bộ điều khiển SATA và cổng mà ổ đĩa phản hồi. DS là chính DS2415+; các khay đánh số từ trái sang phải, rồi xuống dưới.",
	"zh":    "根据硬盘响应所在的 SATA 控制器和端口读出。DS 指 DS2415+ 本机；盘位从左到右、再从上到下编号。",
	"zh-TW": "依據硬碟回應所在的 SATA 控制器與連接埠讀出。DS 指 DS2415+ 本機；槽位由左至右、再由上至下編號。",
}

var helpExpansion = map[string]string{
	"en":    "Read from the port multiplier port the disk answers on. DX is the DX1215 expansion unit; the bays run left to right, then down.",
	"de":    "Abgelesen am Anschluss des Port-Multipliers, an dem die Platte antwortet. DX ist die Erweiterungseinheit DX1215; die Schächte zählen von links nach rechts, dann nach unten.",
	"es":    "Leído del puerto del multiplicador de puertos en el que responde el disco. DX es la unidad de expansión DX1215; las bahías van de izquierda a derecha y luego hacia abajo.",
	"fr":    "Lu d'après le port du multiplicateur de ports sur lequel le disque répond. DX est l'unité d'extension DX1215 ; les baies vont de gauche à droite, puis vers le bas.",
	"vi":    "Đọc từ cổng của bộ nhân cổng mà ổ đĩa phản hồi. DX là thiết bị mở rộng DX1215; các khay đánh số từ trái sang phải, rồi xuống dưới.",
	"zh":    "根据硬盘响应所在的端口倍增器端口读出。DX 指 DX1215 扩展柜；盘位从左到右、再从上到下编号。",
	"zh-TW": "依據硬碟回應所在的連接埠倍增器連接埠讀出。DX 指 DX1215 擴充裝置；槽位由左至右、再由上至下編號。",
}
