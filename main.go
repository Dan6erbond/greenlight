package main

import (
	"embed"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := NewApp()

	err := wails.Run(&options.App{
		Title:     "Greenlight",
		Width:     1280,
		Height:    832,
		MinWidth:  720,
		MinHeight: 480,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 255, G: 255, B: 255, A: 1},
		OnStartup:        app.startup,
		Bind: []any{
			app,
		},
		// Generate real TypeScript enums for the domain's string enums.
		EnumBind: []any{
			domain.AllProviderKinds,
			domain.AllDashboardModes,
			domain.AllFilters,
			domain.AllSorts,
			domain.AllReviewerStates,
			domain.AllCIStates,
			domain.AllMergeStates,
			domain.AllAccountProblemKinds,
		},
		Windows: &windows.Options{
			Theme: windows.SystemDefault,
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
