package seed

const temperature = "Temperature control"

var sampleChecklists = []checklist{
	{name: "Food safety", sections: []section{
		{name: "Cold storage", questions: []question{
			{text: "Fridge 1 at or below 5 °C", critical: true, tag: temperature},
			{text: "Fridge 2 at or below 5 °C", critical: true, photo: true, tag: temperature, action: "Get the fridge back to 5 °C or below."},
			{text: "Freezer at or below -18 °C", tag: temperature},
			{text: "Raw food stored below ready-to-eat food", critical: true},
			{text: "Nothing stored on the fridge floor"},
		}},
		{name: "Hand washing", questions: []question{
			{text: "Hot water, soap and towels at every sink"},
			{text: "Hand sinks clear and used only for hands"},
			{text: "Staff wash hands between tasks"},
			{text: "Cuts covered with blue plasters"},
		}},
		{name: "Food prep", questions: []question{
			{text: "Boards and knives clean and undamaged"},
			{text: "Opened food labelled with date and time", photo: true, action: "Label the opened food with the date and time, or throw it away."},
			{text: "Allergen sheet up to date and on display", critical: true, tag: "Allergens",
				help:    "Check it lists every dish on the menu today and hangs where customers can read it.",
				picture: allergenSheet,
				action:  "Update the allergen sheet and put it back on display."},
		}, groups: []group{
			{name: "Cooking and cooling", questions: []question{
				{text: "Hot food held at 63 °C or above", critical: true, tag: temperature},
				{text: "Cooked food cooled within 90 minutes", photo: true, tag: temperature, action: "Throw the food away and cool the next batch in shallow trays."},
			}},
		}},
		{name: "Cleaning", questions: []question{
			{text: "Cleaning schedule signed for yesterday"},
			{text: "Floors clean and undamaged"},
			{text: "Bins emptied and lids closed"},
			{text: "No sign of pests", critical: true},
		}},
	}},
	{name: "Fire safety", sections: []section{
		{name: "Exits and doors", questions: []question{
			{text: "Exit routes clear", critical: true},
			{text: "Fire doors close fully on their own", critical: true},
			{text: "Exit doors open easily", critical: true},
			{text: "Exit signs lit"},
		}},
		{name: "Equipment", questions: []question{
			{text: "Extinguishers in place and in date"},
			{text: "Fire blanket in place and in date"},
			{text: "Smoke alarms tested this month"},
		}},
		{name: "People and records", questions: []question{
			{text: "Fire warden on shift"},
			{text: "Fire drill held in the last 6 months"},
			{text: "Fire log up to date"},
		}},
	}},
	{name: "Opening checks", sections: []section{
		{name: "Doors and lights", questions: []question{
			{text: "Doors and shutters unlocked and undamaged"},
			{text: "Lights working in every room"},
			{text: "Alarm off and no overnight faults"},
			{text: "Delivery area clear"},
		}},
		{name: "Kitchen", questions: []question{
			{text: "Worktops wiped down before use"},
			{text: "Fridges and freezers running"},
			{text: "Clean aprons and cloths ready"},
			{text: "Hand sinks stocked with soap and towels"},
			{text: "Oven and hob working"},
		}},
		{name: "Front of house", questions: []question{
			{text: "Counter and tables clean"},
			{text: "Prices and menu up to date"},
			{text: "Card reader and till working"},
		}},
	}},
}
