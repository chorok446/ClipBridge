package kr.clipbridge;
import android.app.PendingIntent;
import android.content.Intent;
import android.os.Build;
import android.service.quicksettings.TileService;

public class SendTile extends TileService {
    String operation(){return "put";}
    @Override public void onClick(){
        super.onClick();
        if(isLocked())unlockAndRun(this::launch);else launch();
    }
    @SuppressWarnings("deprecation") private void launch(){
        Intent i=new Intent(this,QuickActivity.class).setAction(operation())
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK|Intent.FLAG_ACTIVITY_MULTIPLE_TASK|Intent.FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS);
        if(Build.VERSION.SDK_INT>=34)startActivityAndCollapse(PendingIntent.getActivity(this,0,i,PendingIntent.FLAG_IMMUTABLE|PendingIntent.FLAG_UPDATE_CURRENT));
        else startActivityAndCollapse(i);
    }
}
