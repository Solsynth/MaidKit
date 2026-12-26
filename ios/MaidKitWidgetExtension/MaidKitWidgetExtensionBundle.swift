import SwiftUI
import WidgetKit

@main
struct MaidKitWidgetExtensionBundle: WidgetBundle {
    var body: some Widget {
        MaidCafeFleetWidget()
        MaidCafeServerStatsWidget()
    }
}
