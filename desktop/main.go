package main

import (
	"image/color"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nulldpi/internal/cli"
)

type lang string

const (
	langEN lang = "en"
	langFA lang = "fa"
	langRU lang = "ru"
	langES lang = "es"
	langZH lang = "zh"
)

type l10n struct {
	title      string
	language   string
	strategy   string
	start      string
	stop       string
	restart    string
	status     string
	test       string
	tune       string
	strategies string
	clear      string
	running    string
	stopped    string
	output     string
	custom     string
}

var tr = map[lang]l10n{
	langEN: {
		title:      "NullDPI Desktop",
		language:   "Language",
		strategy:   "Strategy",
		start:      "Start",
		stop:       "Stop",
		restart:    "Restart",
		status:     "Status",
		test:       "Test",
		tune:       "Tune strategies",
		strategies: "Strategies",
		clear:      "Clear",
		running:    "running",
		stopped:    "stopped",
		output:     "Output",
		custom:     "Custom strategy",
	},
	langFA: {
		title:      "NullDPI دسکتاپ",
		language:   "زبان",
		strategy:   "استراتژی",
		start:      "شروع",
		stop:       "توقف",
		restart:    "راه‌اندازی مجدد",
		status:     "وضعیت",
		test:       "تست",
		tune:       "بررسی استراتژی‌ها",
		strategies: "استراتژی‌ها",
		clear:      "پاک کردن",
		running:    "در حال اجرا",
		stopped:    "متوقف",
		output:     "خروجی",
		custom:     "استراتژی سفارشی",
	},
	langRU: {
		title:      "NullDPI Рабочий стол",
		language:   "Язык",
		strategy:   "Стратегия",
		start:      "Запуск",
		stop:       "Остановка",
		restart:    "Перезапуск",
		status:     "Статус",
		test:       "Тест",
		tune:       "Подбор стратегий",
		strategies: "Стратегии",
		clear:      "Очистить",
		running:    "запущено",
		stopped:    "остановлено",
		output:     "Вывод",
		custom:     "Своя стратегия",
	},
	langES: {
		title:      "NullDPI Escritorio",
		language:   "Idioma",
		strategy:   "Estrategia",
		start:      "Iniciar",
		stop:       "Detener",
		restart:    "Reiniciar",
		status:     "Estado",
		test:       "Probar",
		tune:       "Probar estrategias",
		strategies: "Estrategias",
		clear:      "Limpiar",
		running:    "ejecutándose",
		stopped:    "detenido",
		output:     "Salida",
		custom:     "Estrategia personalizada",
	},
	langZH: {
		title:      "NullDPI 桌面",
		language:   "语言",
		strategy:   "策略",
		start:      "启动",
		stop:       "停止",
		restart:    "重启",
		status:     "状态",
		test:       "测试",
		tune:       "测试全部策略",
		strategies: "策略列表",
		clear:      "清空",
		running:    "运行中",
		stopped:    "已停止",
		output:     "输出",
		custom:     "自定义策略",
	},
}

var strategyChoices = []string{
	"oob:+sni",
	"oob:+sni_end",
	"split:+sni",
	"split:+sni_end",
	"split:1",
	"first-byte",
	"sni-split",
	"disorder",
	"disorder:+sni",
	"tlsrec:+sni",
	"tlsrec:-1+sni_end",
	"tlsrec:-1+sni_end/disorder:+sni",
	"chunk:1",
	"chunk:100",
	"tlsminor:1",
	"none",
	"fake",
	"fake/oob:+sni",
	"fake/split:+sni",
}

// uiWriter turns the command output into complete lines for the log view. The
// core writes plain text to an io.Writer, so writes can end mid-line and a
// single call can carry several lines.
type uiWriter struct {
	mu  sync.Mutex
	buf string
	log func(string)
}

func (w *uiWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf += string(p)
	for {
		i := strings.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		w.log(strings.TrimRight(w.buf[:i], "\r"))
		w.buf = w.buf[i+1:]
	}
	return len(p), nil
}

type readableTheme struct {
	fyne.Theme
}

func (t readableTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	if name == theme.ColorNameDisabled {
		return t.Theme.Color(theme.ColorNameForeground, variant)
	}
	return t.Theme.Color(name, variant)
}

func main() {
	// "start" launches the proxy as a detached copy of this executable with the
	// internal serve command; that copy must run the engine instead of opening a
	// second window. One binary is therefore both the GUI and the core.
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
	}

	a := app.New()
	// Keep disabled log text readable (default theme greys it out).
	a.Settings().SetTheme(readableTheme{theme.DefaultTheme()})
	w := a.NewWindow("NullDPI Desktop")

	current := langEN
	get := func() l10n { return tr[current] }

	out := widget.NewMultiLineEntry()
	out.Disable()

	// The log lives in a scroll container of its own so it can be kept at the
	// newest line; a bare Entry would just grow past the window's bottom.
	var logScroll *container.Scroll

	var mu sync.Mutex
	log := func(s string) {
		// out is a Fyne widget; reads and writes must happen on the main
		// thread. fyne.Do queues the closure on the main loop without
		// blocking, so it is safe both from UI callbacks and from background
		// goroutines. fyne.DoAndWait must not be used here: a UI callback
		// already runs on main, and waiting for the main loop from inside it
		// would deadlock the window.
		fyne.Do(func() {
			mu.Lock()
			defer mu.Unlock()
			if out.Text == "" {
				out.SetText(s)
			} else {
				out.SetText(out.Text + "\n" + s)
			}
			// ScrollToBottom only reads the content's MinSize, which the entry
			// recomputes from its text, so the offset is right immediately
			// after the new line rather than one layout pass behind.
			if logScroll != nil {
				logScroll.ScrollToBottom()
			}
		})
	}

	// Commands run in-process against the same code the CLI uses; a busy guard
	// keeps one long probe from being interleaved with another command's output.
	var busy atomic.Bool
	sink := &uiWriter{log: log}
	// done runs after the command in the Fyne main loop, for commands whose
	// result changes what the window shows (a tuned strategy, for example).
	var runCLI func(done func(), args ...string)
	runCLI = func(done func(), args ...string) {
		if !busy.CompareAndSwap(false, true) {
			log("... still busy with the previous command")
			return
		}
		log("$ nulldpi " + strings.Join(args, " "))
		go func() {
			defer busy.Store(false)
			if code := cli.Run(args, sink, sink); code != 0 {
				log("exit status " + strconv.Itoa(code))
			}
			if done != nil {
				fyne.Do(done)
			}
		}()
	}

	strategySelect := widget.NewSelect(strategyChoices, nil)
	strategySelect.SetSelected(cli.DefaultStrategy())
	customEntry := widget.NewEntry()
	customEntry.SetPlaceHolder(get().custom)

	// tune saves its winner as the default strategy, so show it in the picker.
	// A saved chain that the picker does not list goes in the custom field.
	showSaved := func() {
		saved := cli.CurrentStrategy()
		if saved == "" || saved == "none" {
			return
		}
		for _, c := range strategyChoices {
			if c == saved {
				strategySelect.SetSelected(saved)
				customEntry.SetText("")
				return
			}
		}
		customEntry.SetText(saved)
	}
	showSaved()

	statusLabel := widget.NewLabel("")

	langNames := []string{"English", "فارسی", "Русский", "Español", "中文"}
	langSel := widget.NewSelect(langNames, nil)
	langSel.SetSelected("English")

	startBtn := widget.NewButton("", nil)
	stopBtn := widget.NewButton("", nil)
	restartBtn := widget.NewButton("", nil)
	statusBtn := widget.NewButton("", nil)
	testBtn := widget.NewButton("", nil)
	tuneBtn := widget.NewButton("", nil)
	stratBtn := widget.NewButton("", nil)
	clearBtn := widget.NewButton("", nil)

	startBtn.OnTapped = func() {
		strat := strategySelect.Selected
		if v := strings.TrimSpace(customEntry.Text); v != "" {
			strat = v
		}
		args := []string{"start"}
		if strat != "" {
			args = append(args, "--strategy", strat)
		}
		log("$ " + strings.Join(args, " "))
		runCLI(nil, args...)
	}
	stopBtn.OnTapped = func() {
		log("$ stop")
		runCLI(nil, "stop")
	}
	restartBtn.OnTapped = func() {
		log("$ restart")
		runCLI(nil, "restart")
	}
	statusBtn.OnTapped = func() {
		log("$ status")
		runCLI(nil, "status")
	}
	testBtn.OnTapped = func() {
		log("$ test")
		runCLI(nil, "test")
	}
	tuneBtn.OnTapped = func() {
		log("$ tune")
		runCLI(showSaved, "tune")
	}
	stratBtn.OnTapped = func() {
		log("$ strategies")
		runCLI(nil, "strategies")
	}
	clearBtn.OnTapped = func() {
		out.SetText("")
	}

	refresh := func() {
		s := get()
		w.SetTitle(s.title)
		startBtn.SetText(s.start)
		stopBtn.SetText(s.stop)
		restartBtn.SetText(s.restart)
		statusBtn.SetText(s.status)
		testBtn.SetText(s.test)
		tuneBtn.SetText(s.tune)
		stratBtn.SetText(s.strategies)
		clearBtn.SetText(s.clear)
		customEntry.SetPlaceHolder(s.custom)
		statusLabel.SetText(s.output)
	}
	refresh()

	langSel.OnChanged = func(sel string) {
		switch sel {
		case "English":
			current = langEN
		case "فارسی":
			current = langFA
		case "Русский":
			current = langRU
		case "Español":
			current = langES
		case "中文":
			current = langZH
		}
		refresh()
	}

	top := container.NewVBox(
		container.NewHBox(widget.NewLabel(get().language), langSel),
		container.NewHBox(widget.NewLabel(get().strategy), strategySelect),
		customEntry,
		container.NewHBox(startBtn, stopBtn, restartBtn, statusBtn, testBtn, tuneBtn, stratBtn, clearBtn),
		widget.NewLabel(get().output),
	)
	logScroll = container.NewVScroll(out)
	// Keep the newest line in view from the very first one, before any log is
	// appended (ScrollToBottom on an unsized container is harmless).
	logScroll.ScrollToBottom()
	content := container.NewBorder(top, nil, nil, nil, logScroll)
	w.SetContent(content)
	w.Resize(fyne.NewSize(820, 560))
	w.ShowAndRun()
	_ = statusLabel
}
