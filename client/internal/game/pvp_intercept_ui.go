package game

func (g *Game) confirmIntercept() {
	attacker, target := g.ui.InterceptAttackerFleetID, g.ui.InterceptTargetFleetID
	g.withRum(attacker, func() { g.startIntercept(attacker, target) })
}

func (g *Game) startIntercept(attacker, target string) {
	g.ui.InterceptBusy = true
	g.ui.InterceptError = ""

	go func() {
		defer func() { g.ui.InterceptBusy = false }()

		err := g.api.StartIntercept(attacker, target)
		if err != nil {
			g.ui.InterceptError = friendlyError(err)
			return
		}

		g.Log("[PVP] Interception lancée !")
		g.ui.ShowInterceptConfirm = false
		g.loadPlayerData()
		g.loadPvpTargets()
	}()
}
